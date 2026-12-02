package httpclient

import (
	"net/http"
	"testing"
	"time"
)

func TestBlockNonPublicIP_RejectsLoopback(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443"} {
		if err := blockNonPublicIP("tcp", addr, nil); err == nil {
			t.Errorf("should reject loopback addr %q", addr)
		}
	}
}

func TestBlockNonPublicIP_RejectsPrivate(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"10.0.0.1:443", "192.168.1.1:80", "172.16.0.1:8080", "[fc00::1]:443"} {
		if err := blockNonPublicIP("tcp", addr, nil); err == nil {
			t.Errorf("should reject private addr %q", addr)
		}
	}
}

func TestBlockNonPublicIP_AcceptsPublic(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"8.8.8.8:443", "1.1.1.1:443", "[2001:4860:4860::8888]:443"} {
		if err := blockNonPublicIP("tcp", addr, nil); err != nil {
			t.Errorf("should accept public addr %q: %v", addr, err)
		}
	}
}

func TestBlockNonPublicIP_RejectsMalformedAddress(t *testing.T) {
	t.Parallel()
	if err := blockNonPublicIP("tcp", "not-an-addr", nil); err == nil {
		t.Fatal("should reject malformed address")
	}
}

// A proxy in the environment must never carry a guarded request: the dial
// check would then vet the proxy's address, and the proxy would resolve and
// reach the (possibly internal) target on our behalf. Asserted on the
// transport itself because net/http caches the proxy environment once per
// process, so an end-to-end check would depend on test order.
func TestSafeTransport_IgnoresProxyEnvironment(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.example:3128")
	t.Setenv("HTTP_PROXY", "http://proxy.example:3128")
	if SafeTransport().Proxy != nil {
		t.Fatal("SafeTransport keeps a Proxy func")
	}
	tr, ok := NewSafe(time.Second).Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatalf("the safe client transport (%T) keeps a Proxy func", tr)
	}
}
