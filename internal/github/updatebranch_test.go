package github

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/core"
)

func TestUpdateBranchSuccessAndExpectedHead(t *testing.T) {
	gc := testClient()
	const (
		url     = "https://github.com/acme/app/pull/12"
		oldHead = "0000000000000000000000000000000000000012"
		newHead = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	var calls [][]string
	gh := func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "api -i user"):
			return []byte("HTTP/2.0 200 OK\r\nX-Oauth-Scopes: repo, workflow\r\n\r\n{}"), nil
		case strings.Contains(joined, "pullRequest(number: $number)"):
			return []byte(`{"data":{"repository":{"pullRequest":{"id":"PR_kw12","state":"OPEN","headRefOid":"` + oldHead + `","mergeable":"MERGEABLE"}}}}`), nil
		case strings.Contains(joined, "updatePullRequestBranch"):
			// All-digit SHA must be passed as string (-f), not -F.
			if !strings.Contains(joined, "-f head="+oldHead) || !strings.Contains(joined, "-f id=PR_kw12") {
				t.Errorf("unexpected mutation args: %s", joined)
			}
			return []byte(`{"data":{"updatePullRequestBranch":{"pullRequest":{"headRefOid":"` + newHead + `"}}}}`), nil
		default:
			return nil, errors.New("unexpected call: " + joined)
		}
	}
	got, err := gc.updateBranch(context.Background(), gh, url, oldHead[:10])
	if err != nil || got != newHead {
		t.Fatalf("updateBranch = (%q, %v), want (%q, nil)", got, err, newHead)
	}
}

func TestUpdateBranchSkipsWorkflowWithoutScope(t *testing.T) {
	gc := testClient()
	const url = "https://github.com/acme/app/pull/8"
	s := &scripted{out: map[string]string{
		"api -i user": "HTTP/2.0 200 OK\r\nX-Oauth-Scopes: gist, repo\r\n\r\n{}",
		"api --paginate repos/acme/app/pulls/8/files": ".github/workflows/ci.yml\n",
	}}
	_, err := gc.updateBranch(context.Background(), s.run, url, headA)
	if err == nil || !strings.Contains(err.Error(), "lacks the workflow scope") {
		t.Fatalf("err = %v, want workflow scope error", err)
	}
	if s.count("api graphql") != 0 {
		t.Fatalf("ran graphql despite missing workflow scope: %v", s.calls)
	}
}

func TestUpdateBranchErrors(t *testing.T) {
	const (
		url     = "https://github.com/acme/app/pull/15"
		newHead = "ffffffffffffffffffffffffffffffffffffffff"
	)
	cases := []struct {
		name     string
		node     string
		mutOut   string
		mutErr   error
		wantHead string
		checkErr func(*testing.T, error)
	}{
		{
			name: "head moved before mutation",
			node: `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + newHead + `","mergeable":"MERGEABLE"}}}}`,
			checkErr: func(t *testing.T, err error) {
				if !BranchHeadMoved(err) || err.Error() != core.HeadMoved {
					t.Fatalf("err = %v, want %q", err, core.HeadMoved)
				}
			},
		},
		{
			name: "conflicting on lookup",
			node: `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + headA + `","mergeable":"CONFLICTING"}}}}`,
			checkErr: func(t *testing.T, err error) {
				if !BranchConflict(err) {
					t.Fatalf("err = %v, want BranchConflict", err)
				}
			},
		},
		{
			name:   "conflict on mutation",
			node:   `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + headA + `","mergeable":"MERGEABLE"}}}}`,
			mutOut: `{"errors":[{"message":"merge conflict between base and head"}]}`,
			mutErr: errors.New("gh api: exit status 1"),
			checkErr: func(t *testing.T, err error) {
				if !BranchConflict(err) {
					t.Fatalf("err = %v, want BranchConflict", err)
				}
			},
		},
		{
			name:   "expectedHeadOid mismatch on mutation",
			node:   `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + headA + `","mergeable":"MERGEABLE"}}}}`,
			mutOut: `{"errors":[{"message":"Expected branch to point to ` + headA + `"}]}`,
			mutErr: errors.New("gh api: exit status 1"),
			checkErr: func(t *testing.T, err error) {
				if !BranchHeadMoved(err) {
					t.Fatalf("err = %v, want BranchHeadMoved", err)
				}
			},
		},
		{
			name:     "already up to date returns current head",
			node:     `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + headA + `","mergeable":"MERGEABLE"}}}}`,
			mutOut:   `{"errors":[{"message":"Pull request branch is already up to date."}]}`,
			mutErr:   errors.New("gh api: exit status 1"),
			wantHead: headA,
		},
		{
			name:   "workflow scope refusal learned",
			node:   `{"data":{"repository":{"pullRequest":{"id":"PR_1","state":"OPEN","headRefOid":"` + headA + `","mergeable":"MERGEABLE"}}}}`,
			mutErr: errors.New("GraphQL: refusing to allow an OAuth App to create or update workflow `.github/workflows/ci.yml` without `workflow` scope"),
			checkErr: func(t *testing.T, err error) {
				if !ScopeRefusal(err.Error()) {
					t.Fatalf("err = %v, want ScopeRefusal", err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gc := testClient()
			gh := func(_ context.Context, args ...string) ([]byte, error) {
				joined := strings.Join(args, " ")
				switch {
				case strings.Contains(joined, "api -i user"):
					return []byte("HTTP/2.0 200 OK\r\n\r\n{}"), nil
				case strings.Contains(joined, "pullRequest(number: $number)"):
					return []byte(tc.node), nil
				case strings.Contains(joined, "updatePullRequestBranch"):
					return []byte(tc.mutOut), tc.mutErr
				default:
					return nil, errors.New("unexpected call: " + joined)
				}
			}
			got, err := gc.updateBranch(context.Background(), gh, url, headA)
			if tc.checkErr != nil {
				if err == nil {
					t.Fatalf("got (%q, nil), want error", got)
				}
				tc.checkErr(t, err)
				return
			}
			if err != nil || got != tc.wantHead {
				t.Fatalf("got (%q, %v), want (%q, nil)", got, err, tc.wantHead)
			}
		})
	}
}
