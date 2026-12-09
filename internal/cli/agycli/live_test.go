//go:build live

package agycli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// Run with: go test -tags live -v ./internal/cli/agycli
func TestLiveAgyAdapter(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	ad := Adapter{}
	if !ad.LoggedIn(cli.Auth{Kind: cli.CLILogin}) {
		t.Skip("agy is not logged in on this host")
	}

	lst, err := ad.ListModels(ctx, cli.Launch{Auth: cli.Auth{Kind: cli.CLILogin}})
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(lst.Models) == 0 {
		t.Fatalf("ListModels returned 0 models")
	}
	t.Logf("ListModels returned %d models: %v", len(lst.Models), lst.Reported)

	out, err := ad.Print(ctx, cli.Launch{
		Auth:  cli.Auth{Kind: cli.CLILogin},
		Model: "gemini-3.8-flash",
	}, "Reply with only the exact word PONG and nothing else.", "ping")
	if err != nil {
		t.Fatalf("Print: %v", err)
	}
	t.Logf("Print returned: %q", out)
	if !strings.Contains(strings.ToUpper(out), "PONG") {
		t.Fatalf("unexpected Print output: %q", out)
	}
}

// V0.agy-prompt-steer against the real agy: a message sent while the agent
// writes a long reply steers the turn; the turn ends once, and its end follows
// the steer.
// Run with: go test -tags live -run TestLiveAgySteer -v ./internal/cli/agycli
func TestLiveAgySteer(t *testing.T) {
	t.Parallel()
	ad := Adapter{}
	if !ad.LoggedIn(cli.Auth{Kind: cli.CLILogin}) {
		t.Skip("agy is not logged in on this host")
	}
	sess, err := ad.Start(cli.Launch{Auth: cli.Auth{Kind: cli.CLILogin}, Dir: t.TempDir()}, cli.Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { sess.Kill(); <-sess.Done() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "Write a numbered list of 40 different animals, one per line, with a one-sentence fact each. Do not use any tools."}}, "m1"); err != nil {
		t.Fatal(err)
	}
	var states []string
	var texts []string
	var ends []cli.TurnEnded
	sent := false
	for {
		select {
		case b, ok := <-sess.Events():
			if !ok {
				t.Fatalf("events closed: states %v texts %q", states, texts)
			}
			for _, ev := range b.Events {
				switch e := ev.(type) {
				case cli.Delivery:
					states = append(states, e.MessageID+":"+string(e.State))
					if e.MessageID == "m1" && e.State == cli.Started && !sent {
						sent = true
						time.Sleep(3 * time.Second) // into the reply
						if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "Stop the list now. Reply only with the word BANANA."}}, "m2"); err != nil {
							t.Fatal(err)
						}
					}
				case cli.Message:
					if s := e.PlainText(); s != "" {
						texts = append(texts, s)
					}
				case cli.TurnEnded:
					ends = append(ends, e)
				}
			}
			if len(ends) > 0 {
				t.Logf("states %v", states)
				for i, s := range texts {
					t.Logf("message %d: %d bytes, ends %q", i, len(s), s[max(0, len(s)-40):])
				}
				if ends[0].Reason != "success" {
					t.Fatalf("turn ended %+v", ends[0])
				}
				last := texts[len(texts)-1]
				if !strings.Contains(last, "BANANA") {
					t.Fatalf("the turn's last message does not follow the steer: %q", last)
				}
				want := []string{"m2:accepted", "m2:started", "m2:completed"}
				var got []string
				for _, s := range states {
					if strings.HasPrefix(s, "m2:") {
						got = append(got, s)
					}
				}
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Fatalf("m2 states %v, want %v", got, want)
				}
				return
			}
		case <-ctx.Done():
			t.Fatalf("no result: states %v texts %q", states, texts)
		}
	}
}
