// Package httpclient provides a safe HTTP transport that prevents
// DNS rebinding attacks by validating resolved IPs at dial-time.
//

package httpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
)

// errNonPublicIP is the sentinel for an SSRF-guard refusal, so callers can
// classify it (see Classify) without matching on the message text.
var errNonPublicIP = errors.New("blocked connection to non-public IP")

// blockNonPublicIP is a net.Dialer.Control hook. The dialer invokes it once
// per candidate address, after resolution but before connect, with address
// set to the concrete IP:port the kernel is about to dial. Rejecting a
// non-public IP here closes the DNS-rebinding window at the exact moment of
// connect: the dialer cannot be steered to a private host that a separate,
// earlier resolution would have validated but a later one swapped out.
//
// Because each candidate is vetted individually (rather than pre-resolving
// and pinning a single IP), the dialer keeps its dual-stack Happy Eyeballs
// (RFC 6555) behaviour: a host whose IPv6 address is unreachable still
// connects over IPv4 instead of hanging until the client timeout. Returning
// an error skips only that one candidate.
func blockNonPublicIP(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("split host port: %w", err)
	}
	if !PublicIP(host) {
		// Wrap the sentinel so Classify can recognise this without matching
		// text, while the log still gets the concrete IP that was refused.
		return fmt.Errorf("%w: %s", errNonPublicIP, host)
	}
	return nil
}

// NewSafeDialContext returns a DialContext that rejects connections to
// non-public IPs (anti-SSRF / DNS-rebinding protection) while preserving the
// standard dialer's resolution and dual-stack fallback. Validation runs in
// the Control hook against the concrete IP the kernel is about to dial, so
// it is TOCTOU-safe without pinning a single pre-resolved address — pinning
// would defeat Happy Eyeballs and hang on hosts with a broken IPv6 path.
//
// A nil resolver uses net.DefaultResolver.
func NewSafeDialContext(resolver *net.Resolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		d := &net.Dialer{
			Resolver: resolver, // nil => net.DefaultResolver
			Control:  blockNonPublicIP,
		}
		return d.DialContext(ctx, network, addr)
	}
}

// SafeTransport returns an *http.Transport that inherits http.DefaultTransport
// defaults (connection pooling, TLS handshake timeout, HTTP/2) but replaces
// DialContext with DNS rebinding protection.
//
// It always dials the target directly and ignores HTTP(S)_PROXY: through a
// proxy the dial-time check would vet the proxy's address, and the proxy
// would resolve and reach the (possibly internal) target on our behalf.
func SafeTransport() *http.Transport {
	dt, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{
			DialContext: NewSafeDialContext(nil),
		}
	}
	t := dt.Clone()
	t.Proxy = nil
	t.DialContext = NewSafeDialContext(nil)
	return t
}
