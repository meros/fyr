package api

import (
	"errors"
	"fmt"
	"net/http"
)

// failReply is {"error":msg,"ok":false}: the field order is the one the
// routes wrote as a map, so the bytes stay as they were.
type failReply struct {
	Error string `json:"error"`
	OK    bool   `json:"ok"`
}

// errorReply is {"error":msg}, for a route whose answers carry no ok.
type errorReply struct {
	Error string `json:"error"`
}

// Fail answers a failure as {"error":msg,"ok":false}.
func Fail(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, failReply{Error: msg})
}

// Error answers a failure as {"error":msg}, for a route whose answers carry
// no ok (a read, or a route the CLI reads by its status).
func Error(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, errorReply{Error: msg})
}

// Shape is how a route words a failure: Fail's or Error's.
type Shape int

const (
	// ShapeFail is {"error":msg,"ok":false}.
	ShapeFail Shape = iota
	// ShapeError is {"error":msg}.
	ShapeError
)

// Write answers a failure in the shape.
func (s Shape) Write(w http.ResponseWriter, status int, msg string) {
	if s == ShapeError {
		Error(w, status, msg)
		return
	}
	Fail(w, status, msg)
}

// StatusError is an error with the HTTP status it is answered with.
type StatusError struct {
	Status int
	Err    error
}

func (e *StatusError) Error() string { return e.Err.Error() }
func (e *StatusError) Unwrap() error { return e.Err }

// WithStatus is err answered with status; nil stays nil.
func WithStatus(status int, err error) error {
	if err == nil {
		return nil
	}
	return &StatusError{Status: status, Err: err}
}

// Errorf is a new error answered with status.
func Errorf(status int, format string, a ...any) error {
	return &StatusError{Status: status, Err: fmt.Errorf(format, a...)}
}

// StatusOf is the status err is answered with: a StatusError's, else 500.
func StatusOf(err error) int {
	if se, ok := errors.AsType[*StatusError](err); ok {
		return se.Status
	}
	return http.StatusInternalServerError
}

// Handle is the usual JSON route: it decodes the body into a Req of at most
// limit bytes (a bad body is DecodeBody's answer), calls fn and answers its
// Resp with 200, or its error in shape with StatusOf's status.
func Handle[Req, Resp any](limit int64, shape Shape, fn func(*http.Request, Req) (Resp, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if !DecodeBody(w, r, &req, limit) {
			return
		}
		resp, err := fn(r, req)
		if err != nil {
			shape.Write(w, StatusOf(err), err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, resp)
	}
}
