package core

import (
	"testing"
	"time"
)

// V0.error-voice: a passing provider failure is named the way the owner knows it, by the status the CLI wrote.
func TestOverloadWhat(t *testing.T) {
	for msg, want := range map[string]string{
		"API Error: 529 Overloaded. This is a server-side issue, usually temporary": "The provider is overloaded",
		"API Error: 529 {\"type\":\"error\"}":                                       "The provider is overloaded",
		"API Error: 429 Too Many Requests":                                          "The provider is limiting requests",
		"API Error: Rate limit exceeded":                                            "The provider is limiting requests",
		"API Error: Connection error.":                                              "Fyr cannot reach the provider",
		"API Error: Request timed out.":                                             "Fyr cannot reach the provider",
		"API Error: 500 Internal server error":                                      "The provider is having trouble",
		"API Error: 503 Service unavailable":                                        "The provider is having trouble",
		"":                                                                          "The provider is having trouble",
	} {
		if got := OverloadWhat(msg); got != want {
			t.Errorf("OverloadWhat(%q) = %q, want %q", msg, got, want)
		}
	}
}

// V0.error-voice: one line says what happened and what happens next, never the provider's words.
func TestProviderWaitTextVoice(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local)
	if got := QuotaUntilText(now.Add(40*time.Minute), now); got != "Out of quota until 12:40 · nothing to do" {
		t.Fatalf("quota: %q", got)
	}
	th := &Thread{ID: "t_1", Conversation: Conversation{Failure: &Failure{Class: ClassOverloaded, Message: "API Error: 529 Overloaded.", At: now}}}
	th.OverloadRetries = 1
	at := OverloadRetryAt(th)
	if at == nil {
		t.Fatal("no retry")
	}
	want := "The provider is overloaded · retrying at " + wakeClock(*at, now) + " (2 of 7)"
	if got := OverloadWaitText(th, now); got != want {
		t.Fatalf("overload: %q, want %q", got, want)
	}
	if got := OverloadWaitText(th, at.Add(time.Second)); got != "The provider is overloaded · retrying now" {
		t.Fatalf("overload due: %q", got)
	}
}
