package cli

import (
	"context"
	"errors"
	"io"

	"github.com/meros/fyr/internal/runner"
)

// ErrUnimplemented: the adapter does not do this.
var ErrUnimplemented = errors.New("the CLI adapter does not support this")

// Unimplemented answers every capability of Adapter that is not about
// starting a session with "not supported" or nothing. A test stub embeds it
// and writes only what it scripts.
type Unimplemented struct{}

func (Unimplemented) DefaultBinary() string                             { return "" }
func (Unimplemented) DefaultConfigDir() string                          { return "" }
func (Unimplemented) FastModel([]Model, map[string]string, bool) string { return "" }
func (Unimplemented) LoginSpec([]string, string, bool) LoginSpec        { return LoginSpec{} }
func (Unimplemented) ParseLogin([]byte, bool) LoginOut                  { return LoginOut{} }
func (Unimplemented) RedactLogin(s string) string                       { return s }
func (Unimplemented) LoginNeed(string, bool) string                     { return "" }
func (Unimplemented) ListModels(context.Context, Launch) (Listing, error) {
	return Listing{}, ErrUnimplemented
}
func (Unimplemented) Print(context.Context, Launch, string, string) (string, error) {
	return "", ErrUnimplemented
}
func (Unimplemented) Reattach(runner.Pipe, ReattachState, io.Writer, Handlers) (Session, error) {
	return nil, ErrUnimplemented
}
