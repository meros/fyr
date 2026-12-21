package httpguard

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// DefaultClientTimeout bounds a whole request of a client from NewClient.
const DefaultClientTimeout = 30 * time.Second

// NewClient is an HTTP client with a timeout, for callers that need no more.
func NewClient() *http.Client { return &http.Client{Timeout: DefaultClientTimeout} }

// SmallBody is the cap for the body of a call whose fields are a few short
// strings and flags.
const SmallBody = 4 << 10

// ReadJSON reads the request body into v, at most limit bytes, and returns the
// error without answering: the caller picks the status and text.
func ReadJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v)
}

// TooLargeText is the answer to a body over its cap, in either reply format.
const TooLargeText = "request body too large"

// ReadStatus is the status of a ReadJSON failure: 413 when the body was over
// its cap, else 400. The JSON reply (api.DecodeBody) and the text reply
// (DecodeJSON) both answer by it.
func ReadStatus(err error) int {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

// DecodeJSON reads the request body into v like ReadJSON and answers a failure
// itself as plain text: 413 when the body is over limit, else 400 with
// badText. It reports whether v was filled.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any, limit int64, badText string) bool {
	err := ReadJSON(w, r, v, limit)
	if err == nil {
		return true
	}
	if st := ReadStatus(err); st == http.StatusRequestEntityTooLarge {
		http.Error(w, TooLargeText, st)
	} else {
		http.Error(w, badText, st)
	}
	return false
}
