// Package httperr owns every user-facing API error message. Handlers log the
// raw error and answer with one of these; err.Error() never reaches a client.
package httperr

import (
	"net/http"

	"github.com/goccy/go-json"
)

// User-facing messages.
const (
	MsgInternal        = "Something went wrong on our side. Try again in a minute."
	MsgNotFound        = "Not found."
	MsgBadJSON         = "The request could not be read."
	MsgUnknownPair     = "Pick server types and locations from the board."
	MsgUnknownProvider = "That provider is not tracked here."
	MsgTooManyWatches  = "Pick up to 50 server type and location pairs."
	MsgNoWatches       = "Pick at least one server type."
	MsgChannelDisabled = "That alert channel is not available right now."
	MsgInvalidTarget   = "That doesn't look right. Check it and try again."
	MsgTestFailed      = "We couldn't deliver a test message there. Check it and try again."
	MsgAltcha          = "The spam check didn't pass. Reload the page and try again."
	MsgRateLimited     = "Too many attempts. Try again later."
	MsgLinkInvalid     = "This link is no longer valid."
	MsgUnauthorized    = "This link is no longer valid."
	MsgMethod          = "That method is not allowed here."
	MsgUnavailable     = "Too many live connections right now. Try again in a minute."
	MsgBusy            = "Too many requests at once right now. Try again in a few seconds."
)

// Machine-readable codes.
const (
	CodeInternal        = "internal"
	CodeNotFound        = "not_found"
	CodeBadRequest      = "bad_request"
	CodeUnknownPair     = "unknown_pair"
	CodeUnknownProvider = "unknown_provider"
	CodeTooManyWatches  = "too_many_watches"
	CodeNoWatches       = "no_watches"
	CodeChannelDisabled = "channel_disabled"
	CodeInvalidTarget   = "invalid_target"
	CodeTestFailed      = "test_failed"
	CodeAltcha          = "altcha_failed"
	CodeRateLimited     = "rate_limited"
	CodeLinkInvalid     = "link_invalid"
	CodeUnauthorized    = "unauthorized"
	CodeMethod          = "method_not_allowed"
	CodeUnavailable     = "unavailable"
)

// ErrorBody is the JSON shape of every error response.
type ErrorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// WriteBody writes body as JSON with status.
func WriteBody(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already out; an encode failure can only be a
	// broken connection, which the server's own logging records.
	if err := json.NewEncoder(w).Encode(body); err != nil {
		return
	}
}

// WriteError writes an ErrorBody.
func WriteError(w http.ResponseWriter, status int, msg, code string) {
	WriteBody(w, status, ErrorBody{Error: msg, Code: code})
}

// BadRequest answers 400 with msg and code.
func BadRequest(w http.ResponseWriter, msg, code string) {
	WriteError(w, http.StatusBadRequest, msg, code)
}

// Unprocessable answers 422 with msg and code.
func Unprocessable(w http.ResponseWriter, msg, code string) {
	WriteError(w, http.StatusUnprocessableEntity, msg, code)
}

// Gone answers 410 with msg and code.
func Gone(w http.ResponseWriter, msg, code string) { WriteError(w, http.StatusGone, msg, code) }

// Internal answers 500.
func Internal(w http.ResponseWriter) {
	WriteError(w, http.StatusInternalServerError, MsgInternal, CodeInternal)
}

// NotFound answers 404.
func NotFound(w http.ResponseWriter) { WriteError(w, http.StatusNotFound, MsgNotFound, CodeNotFound) }

// Unauthorized answers 401.
func Unauthorized(w http.ResponseWriter) {
	WriteError(w, http.StatusUnauthorized, MsgUnauthorized, CodeUnauthorized)
}

// TooManyRequests answers 429.
func TooManyRequests(w http.ResponseWriter) {
	WriteError(w, http.StatusTooManyRequests, MsgRateLimited, CodeRateLimited)
}

// MethodNotAllowed answers 405.
func MethodNotAllowed(w http.ResponseWriter) {
	WriteError(w, http.StatusMethodNotAllowed, MsgMethod, CodeMethod)
}

// Unavailable answers 503 with a Retry-After hint.
func Unavailable(w http.ResponseWriter, retryAfterSeconds string) {
	w.Header().Set("Retry-After", retryAfterSeconds)
	WriteError(w, http.StatusServiceUnavailable, MsgUnavailable, CodeUnavailable)
}
