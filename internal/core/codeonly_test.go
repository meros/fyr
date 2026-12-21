package core

import (
	"strings"
	"testing"
	"time"
)

func TestCodeOnlyRefusals(t *testing.T) {
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	open := func(th *Thread, o ChangeOpen, pr string) error {
		_, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeOpen, Thread: th.ID, Args: ChangeOpenArgs{Open: o, PR: pr}}, now)
		return err
	}
	th := &Thread{ID: "t1"}
	for k, want := range map[ChangeKind]string{KindInfra: "run_request", KindHost: "run_request", KindData: "run_request", KindDoc: "ask", KindDesign: "ask", KindOther: "show"} {
		err := open(th, ChangeOpen{Key: "x", Kind: k, Title: "X", Branch: "b"}, "")
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Fatalf("%s: %v", k, err)
		}
	}
	if err := open(th, ChangeOpen{Key: "x", Kind: KindCode, Title: "X"}, ""); err == nil || !strings.Contains(err.Error(), "branch") {
		t.Fatalf("a code change with no branch and no PR: %v", err)
	}
	if err := open(th, ChangeOpen{Key: "x", Title: "X", Branch: "b"}, ""); err != nil {
		t.Fatalf("no kind is code: %v", err)
	}
	x, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, Kind: KindChangeOpen, Thread: th.ID, Args: ChangeOpenArgs{Open: ChangeOpen{Key: "y", Kind: KindCode, Title: "Y", Branch: "y"}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if c := FindChange(x, "y"); c == nil || c.Kind != KindCode {
		t.Fatalf("code change: %+v", c)
	}
	for ask, want := range map[string]string{"apply": "run_request", "deploy": "run_request", "revert": "run_request", "review": "ask", "approve": "ask", "ship": "merge"} {
		_, _, _, err := Reduce(x, &View{}, Input{Source: FromAgent, Kind: KindChangeRequest, Thread: x.ID, Args: ChangeRequest{ID: "d1", Change: "y", Ask: ChangeAsk(ask)}}, now)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", ask, err)
		}
	}
	// V0.one-tool-vocabulary: Fyr's own deploy is the other ask.
	if got := Names(ChangeAsks()); len(got) != 2 || got[0] != string(AskMerge) || got[1] != string(AskFyrDeploy) {
		t.Fatalf("asks: %v", got)
	}
	if got := OpenKinds(); len(got) != 1 || got[0] != KindCode {
		t.Fatalf("kinds: %v", got)
	}
	// Old records still decode: every stored kind stays valid.
	for _, k := range []ChangeKind{KindInfra, KindHost, KindData, KindDoc, KindDesign, KindOther} {
		if !k.Valid() {
			t.Fatalf("%s no longer decodes", k)
		}
	}
}
