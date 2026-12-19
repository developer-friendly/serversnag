// Package smtpfake is a hermetic in-process SMTP server for tests. It
// listens on 127.0.0.1:0 and speaks just enough of RFC 5321 (EHLO,
// AUTH PLAIN/LOGIN, MAIL FROM, RCPT TO, DATA, RSET, NOOP, QUIT) to
// drive go-mail (and any net/smtp client) through a complete send
// without real network or TLS infrastructure.
//
// The server captures every successfully-delivered envelope into
// Messages(). Tests inject failures by calling FailNext with one of the
// FailureMode constants; the failure consumes one connection's worth of
// behavior and then auto-clears so the next send starts on the happy
// path again.
//
// New(t) wires t.Cleanup, exported methods are safe for concurrent use, and
// the listener binds on 127.0.0.1 only. The fake is plaintext-only by design:
// it never advertises STARTTLS.
package smtpfake

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func decodeBase64(s string) string {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return string(raw)
}

// FailureMode is a one-shot failure injected by FailNext.
type FailureMode int

const (
	// FailNone is the zero value (no failure injected).
	FailNone FailureMode = iota
	// FailAuthFail makes AUTH return 535 5.7.8.
	FailAuthFail
	// FailRcptFail makes the next RCPT TO command return 550 5.1.1
	// while leaving subsequent recipients on the same connection
	// (and all later connections) on the happy path. This models
	// per-recipient rejection on a multi-recipient envelope.
	FailRcptFail
	// FailConnDrop closes the connection mid-DATA (after responding
	// to the DATA command but before accepting the terminating dot).
	FailConnDrop
	// FailEHLODrop closes the connection right after responding to
	// EHLO — models a relay that accepts the TCP connection but dies
	// before the session starts.
	FailEHLODrop
	// FailTLSMandatory is a documentation-only tag for tests that
	// drive a TLSMandatory client against the fake. The fake never
	// advertises STARTTLS (it cannot terminate real TLS), so any
	// client in TLSMandatory mode will error out by construction.
	// Pass this constant to FailNext for intent clarity even though
	// no behavior change is required server-side.
	FailTLSMandatory
	// FailRcptTemp makes the next RCPT TO command return 450 4.2.1, a
	// temporary rejection the sender should retry.
	FailRcptTemp
	// FailRsetDrop closes the connection on the next RSET: the message
	// before it was already accepted with 250.
	FailRsetDrop
)

// Sent captures a single delivered envelope.
type Sent struct {
	From     string   // "<sender@example.com>" — raw token after "MAIL FROM"
	To       []string // "<rcpt@example.com>" tokens, in RCPT TO order
	Body     []byte   // raw DATA bytes (CRLFs preserved, terminating "." stripped)
	AuthUser string   // PLAIN/LOGIN username if AUTH was seen, else ""
}

// Server is a hermetic test SMTP server.
type Server struct {
	t        *testing.T
	listener net.Listener
	host     string
	port     int
	username string
	password string

	mu        sync.Mutex
	messages  []Sent
	pendingFM FailureMode // single-shot, cleared on first matching consumption

	wg     sync.WaitGroup
	closed bool
}

// New starts a hermetic SMTP server on 127.0.0.1:0 and registers a
// t.Cleanup to stop it. The server accepts AUTH PLAIN/LOGIN with the
// fixed credentials returned by Username() / Password().
func New(t *testing.T) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("smtpfake listen: %v", err)
	}
	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		if cerr := ln.Close(); cerr != nil {
			t.Logf("smtpfake close listener: %v", cerr)
		}
		t.Fatalf("smtpfake split host/port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		if cerr := ln.Close(); cerr != nil {
			t.Logf("smtpfake close listener: %v", cerr)
		}
		t.Fatalf("smtpfake parse port %q: %v", portStr, err)
	}
	s := &Server{
		t:        t,
		listener: ln,
		host:     host,
		port:     port,
		username: "user",
		password: "pass",
	}
	s.wg.Add(1)
	go s.acceptLoop()
	t.Cleanup(s.Close)
	return s
}

// Addr returns the dialable host:port.
func (s *Server) Addr() string { return fmt.Sprintf("%s:%d", s.host, s.port) }

// Host returns the listener host (always 127.0.0.1).
func (s *Server) Host() string { return s.host }

// Port returns the listener port.
func (s *Server) Port() int { return s.port }

// Username returns the AUTH PLAIN/LOGIN username the server accepts.
func (s *Server) Username() string { return s.username }

// Password returns the AUTH PLAIN/LOGIN password the server accepts.
func (s *Server) Password() string { return s.password }

// Messages returns a snapshot of every successfully-delivered envelope.
func (s *Server) Messages() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Sent, len(s.messages))
	copy(out, s.messages)
	return out
}

// FailNext queues a single-shot failure that auto-clears the moment
// the matching protocol stage executes. FailTLSMandatory is a
// documentation tag (the fake never advertises STARTTLS in any case)
// and storing it has no server-side effect.
func (s *Server) FailNext(m FailureMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingFM = m
}

// Close shuts the listener and waits for all open handlers to drain.
// Safe to call multiple times.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	if err := s.listener.Close(); err != nil {
		// Usually "use of closed network connection" from an idempotent
		// re-Close; logged for visibility, never fatal in teardown.
		s.t.Logf("smtpfake: close listener: %v", err)
	}
	s.wg.Wait()
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer func() {
				if err := c.Close(); err != nil {
					// Conn may already be closed by handle()'s
					// deliberate FailConnDrop path.
					s.t.Logf("smtpfake: close conn: %v", err)
				}
			}()
			s.handle(c)
		}(conn)
	}
}

// consumePending reads the pending one-shot failure without clearing
// it; clearPending is called explicitly when the matching protocol
// stage actually runs.
func (s *Server) consumePending() FailureMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingFM
}

func (s *Server) clearPending(m FailureMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingFM == m {
		s.pendingFM = FailNone
	}
}

func (s *Server) recordMessage(msg Sent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, msg)
}

func (s *Server) handle(conn net.Conn) {
	// 2 second per-conn deadline is plenty for go-mail's full handshake
	// over loopback and protects tests from a client that wedges.
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return
	}
	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)

	writeLine := func(line string) bool {
		if _, err := w.WriteString(line + "\r\n"); err != nil {
			return false
		}
		return w.Flush() == nil
	}

	if !writeLine("220 smtpfake.test ESMTP ready") {
		return
	}

	var (
		inData    bool
		envelope  Sent
		dataBytes []byte
	)

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		if inData {
			if line == "." {
				inData = false
				envelope.Body = dataBytes
				dataBytes = nil

				// Conn-drop fires after 354/DATA terminator: simulate
				// a server that died mid-stream.
				if s.consumePending() == FailConnDrop {
					s.clearPending(FailConnDrop)
					return
				}

				s.recordMessage(envelope)
				envelope = Sent{}
				if !writeLine("250 2.0.0 Ok: queued as SMTPFAKE001") {
					return
				}
				continue
			}
			dataBytes = append(dataBytes, line...)
			dataBytes = append(dataBytes, '\r', '\n')
			continue
		}

		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			// We never advertise STARTTLS — the fake speaks plaintext
			// only. Clients in TLSOpportunistic mode happily proceed
			// without an upgrade; clients in TLSMandatory mode error
			// out, which is exactly what the FailTLSMandatory case
			// wants to assert.
			lines := []string{
				"250-smtpfake.test Hello",
				"250-AUTH PLAIN LOGIN",
				"250 8BITMIME",
			}
			for _, ln := range lines {
				if !writeLine(ln) {
					return
				}
			}
			if s.consumePending() == FailEHLODrop {
				s.clearPending(FailEHLODrop)
				return
			}
		case strings.HasPrefix(upper, "AUTH"):
			if s.consumePending() == FailAuthFail {
				s.clearPending(FailAuthFail)
				if !writeLine("535 5.7.8 Authentication credentials invalid") {
					return
				}
				continue
			}
			envelope.AuthUser = parseAuthUser(line, r, writeLine)
			if !writeLine("235 2.7.0 Authentication succeeded") {
				return
			}
		case strings.HasPrefix(upper, "MAIL FROM"):
			envelope.From = strings.TrimSpace(line[len("MAIL FROM"):])
			envelope.From = strings.TrimPrefix(envelope.From, ":")
			envelope.From = strings.TrimSpace(envelope.From)
			if !writeLine("250 2.1.0 Sender ok") {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO"):
			switch s.consumePending() {
			case FailRcptFail:
				s.clearPending(FailRcptFail)
				if !writeLine("550 5.1.1 Recipient address rejected") {
					return
				}
				continue
			case FailRcptTemp:
				s.clearPending(FailRcptTemp)
				if !writeLine("450 4.2.1 Mailbox busy, try again later") {
					return
				}
				continue
			default:
			}
			rcpt := strings.TrimSpace(line[len("RCPT TO"):])
			rcpt = strings.TrimPrefix(rcpt, ":")
			rcpt = strings.TrimSpace(rcpt)
			envelope.To = append(envelope.To, rcpt)
			if !writeLine("250 2.1.5 Recipient ok") {
				return
			}
		case upper == "DATA":
			if !writeLine("354 End data with <CR><LF>.<CR><LF>") {
				return
			}
			inData = true
		case strings.HasPrefix(upper, "QUIT"):
			// Best-effort goodbye; the session is over either way.
			if !writeLine("221 2.0.0 Bye") {
				return
			}
			return
		case strings.HasPrefix(upper, "RSET"):
			if s.consumePending() == FailRsetDrop {
				s.clearPending(FailRsetDrop)
				return
			}
			envelope = Sent{}
			if !writeLine("250 2.0.0 Ok") {
				return
			}
		case strings.HasPrefix(upper, "NOOP"):
			if !writeLine("250 2.0.0 Ok") {
				return
			}
		default:
			if !writeLine("502 5.5.2 Command not implemented") {
				return
			}
		}
	}
}

// parseAuthUser extracts the username from an AUTH PLAIN/LOGIN exchange
// for telemetry. Failure to parse is non-fatal — we still respond with
// 235 because the test harness trusts the test, not the wire format.
func parseAuthUser(line string, r *bufio.Reader, writeLine func(string) bool) string {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return ""
	}
	mech := strings.ToUpper(parts[1])
	switch mech {
	case "PLAIN":
		if len(parts) >= 3 {
			return decodePlainUser(parts[2])
		}
		// PLAIN with no inline initial response — server prompts "334 ".
		if !writeLine("334 ") {
			return ""
		}
		resp, err := r.ReadString('\n')
		if err != nil {
			return ""
		}
		return decodePlainUser(strings.TrimRight(resp, "\r\n"))
	case "LOGIN":
		// 334 <base64 'Username:'>
		if !writeLine("334 VXNlcm5hbWU6") {
			return ""
		}
		userResp, err := r.ReadString('\n')
		if err != nil {
			return ""
		}
		if !writeLine("334 UGFzc3dvcmQ6") {
			return ""
		}
		if _, err := r.ReadString('\n'); err != nil {
			return ""
		}
		return decodeBase64(strings.TrimRight(userResp, "\r\n"))
	}
	return ""
}

func decodePlainUser(b64 string) string {
	raw := decodeBase64(b64)
	// PLAIN format: \0username\0password
	parts := strings.SplitN(raw, "\x00", 3)
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}
