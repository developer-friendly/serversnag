// Package tsid generates and encodes TSIDs (Time-Sorted IDs), the primary
// keys. IDs are int64 internally (SQLite INTEGER PRIMARY KEY) and Crockford
// Base32 strings externally (API responses, URLs): JSONID marshals one as the
// other, so a raw int64 never reaches the wire as a decimal string.
package tsid

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/goccy/go-json"

	gotsid "github.com/rushysloth/go-tsid"

	"github.com/caarlos0/env/v11"
)

// liveClock is a gotsid.Clock backed by the live wall clock, read on every
// call.
//
// It exists to work around a silent defect in rushysloth/go-tsid v1.0.6:
// when no clock is supplied, tsidFactoryBuilder.GetClock() assigns a
// *snapshot* — the time.Time value returned by time.Now().UTC() — as the
// factory Clock. A time.Time satisfies the Clock interface (it has a
// UnixMilli method) but its UnixMilli() returns the same instant forever,
// so factory.getTime() sees `time <= lastTime` on every Generate and only
// ever increments the counter. The 42-bit millisecond component therefore
// FREEZES at process-start time: every ID minted for the lifetime of the
// process shares one timestamp prefix and differs only in the 22-bit
// counter.
//
// Consequences: (1) IDs stop being time-sorted — GetUnixMillis() on any ID
// reports process-start time, off by up to the whole process lifetime;
// (2) because node bits are 0 here, the only thing keeping IDs unique
// across processes is the timestamp prefix, so the cross-process collision
// margin collapses to "two processes must not start in the same
// millisecond" — a real hazard during rolling deploys, crash loops, or HA
// replicas, where a primary-key collision silently fails an insert (e.g. an
// alert set that "never shows up" with nothing obvious logged).
//
// Passing an explicit live clock restores a real per-call wall-clock read,
// which is what the library's own README assumes.
type liveClock struct{}

// UnixMilli reports the current wall-clock time in milliseconds, satisfying
// gotsid.Clock.
func (liveClock) UnixMilli() int64 { return time.Now().UTC().UnixMilli() }

// ErrInvalid is returned (wrapped) by Decode when the input is not a
// valid Crockford Base32 TSID. Sentinel so callers (e.g. the unsubscribe
// handler) can distinguish "user-supplied bad input" from "database/IO
// error" and pick the right HTTP status.
var ErrInvalid = errors.New("invalid TSID")

var (
	factory *gotsid.TsidFactory
	once    sync.Once

	// genMu serialises Generate() to work around an upstream race in
	// rushysloth/go-tsid v1.0.6: Generate reads factory.counter outside
	// the lock that protects it, so concurrent calls can return
	// duplicate IDs. See TestFactory_NoCollisionUnderLoad.
	genMu sync.Mutex

	cfg config
)

type config struct {
	NodeID string `env:"TSID_NODE_ID"`
}

func init() {
	once.Do(func() {
		err := env.Parse(&cfg)
		if err != nil {
			panic(fmt.Sprintf("tsid parse config: %v", err))
		}

		var nodeID int32
		if cfg.NodeID != "" {
			n, err := strconv.Atoi(cfg.NodeID)
			if err == nil && n >= 0 {
				nodeID = int32(n) // #nosec G109 G115 -- validated 0-1023, fits int32 //nolint:gosec
			}
		}
		f, err := gotsid.TsidFactoryBuilder().
			WithNode(nodeID).
			WithClock(liveClock{}).
			Build()
		if err != nil {
			panic(fmt.Sprintf("tsid factory init: %v", err))
		}
		factory = f
	})
}

// New generates a new TSID as int64. Safe for concurrent use.
func New() (int64, error) {
	genMu.Lock()
	defer genMu.Unlock()
	t, err := factory.Generate()
	if err != nil {
		return 0, fmt.Errorf("tsid generate: %w", err)
	}
	return t.ToNumber(), nil
}

// Encode converts an int64 TSID to its Crockford Base32 string representation.
func Encode(id int64) string {
	return gotsid.FromNumber(id).ToString()
}

// Decode parses a Crockford Base32 string back to int64.
// Returns an error if the string is not a valid TSID.
func Decode(s string) (id int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			id = 0
			err = fmt.Errorf("%w %q", ErrInvalid, s)
		}
	}()
	t := gotsid.FromString(s)
	if t == nil {
		return 0, fmt.Errorf("%w %q", ErrInvalid, s)
	}
	return t.ToNumber(), nil
}

// JSONIDPtr converts *int64 to *JSONID (nil-safe).
func JSONIDPtr(p *int64) *JSONID {
	if p == nil {
		return nil
	}
	v := JSONID(*p)
	return &v
}

// JSONID is an int64 that marshals as Crockford Base32 in JSON.
// Use for entity ID fields in structs serialized to/from the API.
// Internally it's int64 — cast freely: int64(id) or JSONID(n).
type JSONID int64

// MarshalJSON encodes the ID as a Crockford Base32 JSON string.
func (id JSONID) MarshalJSON() ([]byte, error) {
	return []byte(`"` + Encode(int64(id)) + `"`), nil
}

// UnmarshalJSON decodes a Crockford Base32 JSON string or a JSON number.
func (id *JSONID) UnmarshalJSON(data []byte) error {
	if len(data) >= 2 && data[0] == '"' {
		s := string(data[1 : len(data)-1])
		n, err := Decode(s)
		if err != nil {
			return err
		}
		*id = JSONID(n)
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("invalid TSID: %w", err)
	}
	*id = JSONID(n)
	return nil
}
