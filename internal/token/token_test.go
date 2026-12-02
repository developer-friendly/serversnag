package token

import (
	"errors"
	"testing"
)

func TestDeriverRoundTrip(t *testing.T) {
	d := NewDeriver("k-0123456789abcdef0123456789abcdef")
	for _, id := range []int64{1, 812345678901234567, 0x7fffffffffffffff} {
		for _, p := range []Purpose{PurposeManage, PurposeUnsubscribe} {
			tok := d.Token(p, id)
			if len(tok) != 32 {
				t.Fatalf("token length %d, want 32 (%q)", len(tok), tok)
			}
			got, err := d.Parse(p, tok)
			if err != nil || got != id {
				t.Fatalf("Parse(%s) = %d, %v; want %d", p, got, err, id)
			}
		}
	}
}

func TestDeriverRejects(t *testing.T) {
	d := NewDeriver("k-0123456789abcdef0123456789abcdef")
	tok := d.Token(PurposeManage, 42)
	flipped := []byte(tok)
	if flipped[20] == 'A' {
		flipped[20] = 'B'
	} else {
		flipped[20] = 'A'
	}
	other := NewDeriver("another-key-0123456789abcdef012345")
	tests := []struct {
		name string
		run  func() error
	}{
		{"wrong purpose", func() error { _, err := d.Parse(PurposeUnsubscribe, tok); return err }},
		{"flipped char", func() error { _, err := d.Parse(PurposeManage, string(flipped)); return err }},
		{"wrong key", func() error { _, err := other.Parse(PurposeManage, tok); return err }},
		{"empty", func() error { _, err := d.Parse(PurposeManage, ""); return err }},
		{"not base64", func() error { _, err := d.Parse(PurposeManage, "!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!"); return err }},
		{"truncated", func() error { _, err := d.Parse(PurposeManage, tok[:20]); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
}

func TestNewVerify(t *testing.T) {
	plain, hash, err := NewVerify()
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 43 {
		t.Fatalf("plain length %d, want 43", len(plain))
	}
	if len(hash) != 64 || HashVerify(plain) != hash {
		t.Fatalf("hash %q does not match HashVerify(plain)", hash)
	}
	plain2, _, err := NewVerify()
	if err != nil || plain2 == plain {
		t.Fatal("two verify tokens must differ")
	}
}
