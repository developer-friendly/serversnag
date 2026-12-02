package httpclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPublicIP(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", false},
		{"10.1.2.3", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"::1", false},
		{"fc00::1", false},
		{"fe80::1", false},
		{"100.64.0.1", false},
		{"0.0.0.0", false},
		{"::ffff:127.0.0.1", false},
		{"2002:7f00:1::", false}, // 6to4 wrapping 127.0.0.1
		{"1.1.1.1", true},
		{"2606:4700::1111", true},
		{"not-an-ip", false},
	}
	for _, tt := range tests {
		if got := PublicIP(tt.ip); got != tt.want {
			t.Errorf("PublicIP(%q) = %v, want %v", tt.ip, got, tt.want)
		}
	}
}

func TestNewSafeRejectsLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	resp, err := NewSafe(2 * time.Second).Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("safe client reached a loopback server")
	}
}

func TestNewReachesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	resp, err := New(2 * time.Second).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestNewSafeStopsAfterThreeRedirects(t *testing.T) {
	c := NewSafe(time.Second)
	req := httptest.NewRequest(http.MethodGet, "https://example.com", nil)
	via := []*http.Request{req, req, req}
	if err := c.CheckRedirect(req, via); err == nil {
		t.Fatal("fourth hop must be refused")
	}
}

func TestNewSafeRedirectsStayOnHTTPS443(t *testing.T) {
	c := NewSafe(time.Second)
	via := []*http.Request{httptest.NewRequest(http.MethodGet, "https://example.com", nil)}
	for target, ok := range map[string]bool{
		"https://other.example/hook":      true,
		"https://other.example:443/hook":  true,
		"https://other.example:6379/hook": false,
		"https://other.example:8443/hook": false,
		"http://other.example/hook":       false,
	} {
		err := c.CheckRedirect(httptest.NewRequest(http.MethodGet, target, nil), via)
		if (err == nil) != ok {
			t.Errorf("redirect to %s: err %v, want allowed=%v", target, err, ok)
		}
	}
}
