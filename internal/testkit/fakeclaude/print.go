package fakeclaude

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// printMain is `claude -p`: one prompt on stdin, one result message out.
func (f *fake) printMain(stdin io.Reader) {
	in, _ := io.ReadAll(stdin)
	prompt := string(in)
	if os.Getenv("FYR_FAKE_PRINT_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake print failed")
		os.Exit(1)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	f.write(msg{"type": "result", "subtype": "success", "is_error": false, "result": "echo: " + line, "session_id": "print", "num_turns": 1})
}
