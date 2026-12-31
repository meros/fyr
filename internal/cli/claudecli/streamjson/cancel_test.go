package streamjson

import (
	"io"
	"slices"
	"testing"

	"github.com/meros/fyr/internal/runner"
)

// linesPipe is a process that wrote lines and ended.
type linesPipe struct {
	runner.Pipe
	lines []string
}

func (p *linesPipe) ReadLine() ([]byte, int64, error) {
	if len(p.lines) == 0 {
		return nil, 0, io.EOF
	}
	l := p.lines[0]
	p.lines = p.lines[1:]
	return []byte(l), 0, nil
}
func (p *linesPipe) WriteLine([]byte) error { return nil }
func (p *linesPipe) Wait() error            { return nil }
func (p *linesPipe) Ack(int64, []int64)     {}

// V0.cancel-wins: the reader names a permission request before the cancel
// that follows it, even when its goroutine has not run; a hook callback is
// no permission request.
func TestRequestIsNotedBeforeItsCancel(t *testing.T) {
	var got []string // written on the reader alone, read after Done
	release := make(chan struct{})
	defer close(release)
	c := Open(&linesPipe{lines: []string{
		`{"type":"control_request","request_id":"h1","request":{"subtype":"hook_callback","callback_id":"x"}}`,
		`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash"}}`,
		`{"type":"control_cancel_request","request_id":"r1"}`,
	}}, nil, func(c *Client) {
		c.OnCanUseTool = func(Msg) Msg { <-release; return Msg{} }
		c.OnRequest = func(id string) { got = append(got, "request "+id) }
		c.OnCancel = func(id string) { got = append(got, "cancel "+id) }
	})
	<-c.Done()
	if want := []string{"request r1", "cancel r1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
