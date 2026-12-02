package api

import (
	"context"
	"errors"
	"testing"

	"github.com/goccy/go-json"
)

func TestReadyz(t *testing.T) {
	ok := testServer(t, func(d *Deps) {
		d.Ready = func(context.Context) error { return nil }
		d.Version, d.Digest = "edge-abc", "d1g"
	})
	rec := get(t, ok, "/readyz")
	var r ReadyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || rec.Code != 200 || r.Version != "edge-abc" || r.Digest != "d1g" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	down := testServer(t, func(d *Deps) { d.Ready = func(context.Context) error { return errors.New("db closed") } })
	if rec := get(t, down, "/readyz"); rec.Code != 503 {
		t.Fatalf("db down %d", rec.Code)
	}
}
