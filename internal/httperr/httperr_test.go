package httperr

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteErrorShape(t *testing.T) {
	rec := httptest.NewRecorder()
	BadRequest(rec, MsgUnknownPair, CodeUnknownPair)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
	want := `{"error":"Pick server types and locations from the board.","code":"unknown_pair"}` + "\n"
	if rec.Body.String() != want {
		t.Fatalf("body %q, want %q", rec.Body.String(), want)
	}
}

func TestHelpersStatus(t *testing.T) {
	tests := []struct {
		name string
		fn   func(http.ResponseWriter)
		code int
	}{
		{"internal", Internal, http.StatusInternalServerError},
		{"not found", NotFound, http.StatusNotFound},
		{"unauthorized", Unauthorized, http.StatusUnauthorized},
		{"too many", TooManyRequests, http.StatusTooManyRequests},
		{"method", MethodNotAllowed, http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tt.fn(rec)
			if rec.Code != tt.code {
				t.Fatalf("status %d, want %d", rec.Code, tt.code)
			}
		})
	}
}
