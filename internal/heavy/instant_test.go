package heavy

import (
	"encoding/json"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.admission-blips: on 9 Dec `chmod +x` and `docker ps` were learned heavy
// classes and held agents at the gate for the 10-minute cap. An instant or
// read-only command is never learned, never named as a late class, and a
// learned one is dropped at load.
func TestInstantCommandsAreNeverHeavy(t *testing.T) {
	for _, cmd := range []string{
		"chmod +x scripts/acme.sh",
		"docker ps",
		"docker ps -a --format '{{.Names}}'",
		"docker stats --no-stream",
		"docker compose ps",
		"docker logs acme-db | tail -20",
		"kubectl get pods -n acme",
		"systemctl --user status fyrd",
		"cd /tmp && ls -la && chmod 755 x && touch y",
		"f=$(ls -t docs | head -1); cat \"$f\"",
	} {
		if p, _ := Suggest(cmd); p != "" {
			t.Errorf("Suggest(%q) = %q, want nothing", cmd, p)
		}
		if c := Default().Class(cmd); c != "" {
			t.Errorf("Class(%q) = %q", cmd, c)
		}
	}
	for _, p := range []string{"f=", "X=1", `chmod \+x`, "docker ps", "docker stats", "docker compose ps", "kubectl get", "cp", "mv"} {
		if !Trivial(p) {
			t.Errorf("Trivial(%q) = false", p)
		}
	}
	for _, p := range []string{"docker build", "docker compose up", "docker run", "kubectl apply", "make test"} {
		if Trivial(p) {
			t.Errorf("Trivial(%q) = true: it does work of its own", p)
		}
	}
	// A heavy part later on the line still names the job.
	if p, _ := Suggest("chmod +x scripts/acme.sh && ./gradlew assemble"); p != `\./gradlew assemble` {
		t.Errorf("Suggest picked %q", p)
	}
	if c := Default().Class("chmod +x x.sh && make test"); c != "make test" {
		t.Errorf("Class = %q", c)
	}
	// Late admission (Calls.Class) names no class for a thread whose last call was docker ps.
	var calls Calls
	calls.Note("t_a", "docker ps", t0)
	if c, _ := calls.Class(Default(), "t_a", "/tmp", t0, ""); c != "" {
		t.Errorf("Calls.Class = %q", c)
	}
}

func TestLearnedInstantClassesAreDroppedAtLoad(t *testing.T) {
	b, m, kv := newBook(t)
	raw, _ := json.Marshal([]resource.Added{
		{Pattern: `chmod \+x`, Kind: "test", Name: "chmod +x", Learned: true, Hard: true},
		{Pattern: `docker ps`, Kind: "test", Name: "docker ps", Learned: true, Hard: true},
		{Pattern: `\./gradlew assemble`, Kind: "build", Name: "./gradlew assemble", Learned: true},
	})
	kv[addedKey] = string(raw)
	b.Load()
	if got := b.Added(); len(got) != 1 || got[0].Name != "./gradlew assemble" {
		t.Fatalf("kept %+v", got)
	}
	for _, cmd := range []string{"chmod +x scripts/acme.sh", "docker ps"} {
		if c := m.Class(cmd); c != "" {
			t.Errorf("Class(%q) = %q after load", cmd, c)
		}
	}
	if c := m.Class("./gradlew assemble"); c == "" {
		t.Error("the real learned class was dropped")
	}
}
