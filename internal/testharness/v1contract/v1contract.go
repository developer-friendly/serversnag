// Package v1contract compares what the service emits with goldens recorded
// from v1.0.0: the API the deployed site and self-hosters read, the event
// stream, and what every alert channel receives.
//
// A golden is never regenerated to make a change pass. -update-v1 exists only
// to add a new capture. Goldens live in testdata/v1 of the calling package.
package v1contract

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"

	"github.com/goccy/go-json"
)

var update = flag.Bool("update-v1", false, "write v1 goldens (only when adding a capture, never to make a change pass)")

// Values that differ from run to run, replaced before anything is compared.
var volatile = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z`), "<time>"},
	{regexp.MustCompile(`\d{2}:\d{2}:\d{2} UTC`), "<clock> UTC"},
	{regexp.MustCompile(`Checked \d+s ago`), "Checked <n>s ago"},
	{regexp.MustCompile(`127\.0\.0\.1:\d+`), "127.0.0.1:<port>"},
	{regexp.MustCompile(`([#?&]t=)[A-Za-z0-9_.~-]+`), "${1}<token>"},
	{regexp.MustCompile(`sha256=[0-9a-f]{64}`), "sha256=<sig>"},
	{regexp.MustCompile(`"event_id":"?[0-9A-Za-z]+"?`), `"event_id":"<id>"`},
	{regexp.MustCompile(`"id":"[0-9A-Z]{13}"`), `"id":"<id>"`},
	{regexp.MustCompile(`"webhook_secret":"[0-9a-f]{64}"`), `"webhook_secret":"<secret>"`},
}

// Normalize replaces what differs from run to run: times, ports, tokens, ids.
func Normalize(s string) string {
	for _, v := range volatile {
		s = v.re.ReplaceAllString(s, v.with)
	}
	return s
}

func goldenPath(name string) string { return filepath.Join("testdata", "v1", name) }

// golden returns the stored capture, writing it first under -update-v1.
func golden(t testing.TB, name string, got []byte) []byte {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(goldenPath(name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath(name), got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath(name))
	if err != nil {
		t.Fatalf("%v (a new capture is added with -update-v1)", err)
	}
	return want
}

// Exact compares a text capture with testdata/v1/name byte for byte.
func Exact(t testing.TB, name, got string) {
	t.Helper()
	if want := string(golden(t, name, []byte(got))); want != got {
		t.Errorf("%s changed.\n--- v1\n%s\n--- now\n%s", name, want, got)
	}
}

// Compatible compares a JSON capture with testdata/v1/name: see Incompatibilities.
func Compatible(t testing.TB, name string, got []byte) {
	t.Helper()
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatalf("%s is not JSON: %v\n%s", name, err, got)
	}
	want := golden(t, name, append(pretty.Bytes(), '\n'))
	for _, problem := range Incompatibilities(want, got) {
		t.Errorf("%s: %s", name, problem)
	}
}

// Incompatibilities lists where now breaks a client written against v1:
// a key that is gone, a value or type that changed, an array of another
// length or order. Keys that v1 did not have are allowed.
func Incompatibilities(v1, now []byte) []string {
	var a, b any
	if err := json.Unmarshal(v1, &a); err != nil {
		return []string{"v1 golden is not JSON: " + err.Error()}
	}
	if err := json.Unmarshal(now, &b); err != nil {
		return []string{"response is not JSON: " + err.Error()}
	}
	var out []string
	diff("$", a, b, &out)
	return out
}

func diff(path string, v1, now any, out *[]string) {
	switch want := v1.(type) {
	case map[string]any:
		got, ok := now.(map[string]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: was an object, is %T", path, now))
			return
		}
		keys := make([]string, 0, len(want))
		for k := range want {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v, present := got[k]
			if !present {
				*out = append(*out, fmt.Sprintf("%s.%s: missing", path, k))
				continue
			}
			diff(path+"."+k, want[k], v, out)
		}
	case []any:
		got, ok := now.([]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: was an array, is %T", path, now))
			return
		}
		if len(got) != len(want) {
			*out = append(*out, fmt.Sprintf("%s: had %d items, has %d", path, len(want), len(got)))
			return
		}
		for i := range want {
			diff(fmt.Sprintf("%s[%d]", path, i), want[i], got[i], out)
		}
	default:
		if !reflect.DeepEqual(v1, now) {
			*out = append(*out, fmt.Sprintf("%s: was %v, is %v", path, v1, now))
		}
	}
}
