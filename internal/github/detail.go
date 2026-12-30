package github

// The PR tab's detail, the owner's merge and the re-run of failed checks.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

type Label struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type Review struct {
	Author string     `json:"author"`
	State  string     `json:"state"`
	At     *time.Time `json:"at,omitempty"`
}

// Check is a CheckRun or a commit status. State is fail, running, pass or skipped.
type Check struct {
	Name        string     `json:"name"`
	Workflow    string     `json:"workflow,omitempty"`
	State       string     `json:"state"`
	Status      string     `json:"status,omitempty"`
	Conclusion  string     `json:"conclusion,omitempty"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	URL         string     `json:"url,omitempty"`
	// a run's creation and event, a status's description; the
	// poll reads them, the detail does not serve them.
	RunCreatedAt *time.Time `json:"-"`
	RunEvent     string     `json:"-"`
	Description  string     `json:"-"`
	// Covered: a passed merge train stands in for the check's run (CoverRuns).
	Covered bool `json:"-"`
}

type Comment struct {
	Author string     `json:"author"`
	Body   string     `json:"body"`
	At     *time.Time `json:"at,omitempty"`
	URL    string     `json:"url,omitempty"`
}

// ReviewThread is an unresolved review thread.
type ReviewThread struct {
	Path     string    `json:"path"`
	Line     int       `json:"line,omitempty"`
	Outdated bool      `json:"outdated"`
	URL      string    `json:"url,omitempty"`
	Comments []Comment `json:"comments"`
}

// Detail is what GET /api/threads/{id}/pr returns.
type Detail struct {
	URL            string         `json:"url"`
	Repo           string         `json:"repo"`
	Number         int            `json:"number"`
	Title          string         `json:"title"`
	Body           string         `json:"body"`
	State          core.PRState   `json:"state"`
	Draft          bool           `json:"draft"`
	Author         string         `json:"author"`
	Head           string         `json:"head"`
	Base           string         `json:"base"`
	HeadSha        string         `json:"headSha"`
	Additions      int            `json:"additions"`
	Deletions      int            `json:"deletions"`
	ChangedFiles   int            `json:"changedFiles"`
	Labels         []Label        `json:"labels"`
	Mergeable      string         `json:"mergeable"`
	MergeState     string         `json:"mergeState"`
	ReviewDecision string         `json:"reviewDecision"`
	Reviews        []Review       `json:"reviews"`
	Checks         []Check        `json:"checks"`
	Threads        []ReviewThread `json:"threads"`
	ThreadsError   string         `json:"threadsError,omitempty"`
	FetchedAt      time.Time      `json:"fetchedAt"`

	// Checked is the checks summed up (summarize): pending also
	// when no check has reported yet on a repo with CI.
	Checked core.Checks `json:"checked"`
}

const viewFields = "number,url,title,body,state,isDraft,author,headRefName,baseRefName,headRefOid,additions,deletions,changedFiles,labels,mergeable,mergeStateStatus,reviewDecision,latestReviews,statusCheckRollup"

type login struct {
	Login string `json:"login"`
}

func (l *login) name() string {
	if l == nil || l.Login == "" {
		return "ghost"
	}
	return l.Login
}

// ts drops GitHub's zero time ("0001-01-01T00:00:00Z").
func ts(t time.Time) *time.Time {
	if t.IsZero() || t.Year() < 2000 {
		return nil
	}
	return &t
}

// fetchDetail reads one PR with gh pr view (without review threads).
func (c *Client) fetchDetail(ctx context.Context, gh ghclient.Runner, url string) (Detail, error) {
	repo, n, ok := core.ParsePR(url)
	canon, _ := core.CanonicalPR(url)
	if !ok {
		return Detail{}, fmt.Errorf("not a PR URL: %s", url)
	}
	out, err := gh(ctx, "pr", "view", "--json", viewFields, "--", canon)
	if err != nil {
		return Detail{}, Friendly(err)
	}
	var v struct {
		Number         int     `json:"number"`
		URL            string  `json:"url"`
		Title          string  `json:"title"`
		Body           string  `json:"body"`
		State          string  `json:"state"`
		IsDraft        bool    `json:"isDraft"`
		Author         *login  `json:"author"`
		Head           string  `json:"headRefName"`
		Base           string  `json:"baseRefName"`
		HeadSha        string  `json:"headRefOid"`
		Additions      int     `json:"additions"`
		Deletions      int     `json:"deletions"`
		ChangedFiles   int     `json:"changedFiles"`
		Labels         []Label `json:"labels"`
		Mergeable      string  `json:"mergeable"`
		MergeState     string  `json:"mergeStateStatus"`
		ReviewDecision string  `json:"reviewDecision"`
		Reviews        []struct {
			Author      *login    `json:"author"`
			State       string    `json:"state"`
			SubmittedAt time.Time `json:"submittedAt"`
		} `json:"latestReviews"`
		Rollup []struct {
			Typename    string    `json:"__typename"`
			Name        string    `json:"name"`
			Context     string    `json:"context"`
			Workflow    string    `json:"workflowName"`
			Status      string    `json:"status"`
			Conclusion  string    `json:"conclusion"`
			State       string    `json:"state"`
			StartedAt   time.Time `json:"startedAt"`
			CompletedAt time.Time `json:"completedAt"`
			DetailsURL  string    `json:"detailsUrl"`
			TargetURL   string    `json:"targetUrl"`
		} `json:"statusCheckRollup"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return Detail{}, fmt.Errorf("gh pr view: %w", err)
	}
	d := Detail{URL: url, Repo: repo, Number: n, Title: v.Title, Body: v.Body, State: core.PRState(v.State), Draft: v.IsDraft,
		Author: v.Author.name(), Head: v.Head, Base: v.Base, HeadSha: v.HeadSha, Additions: v.Additions,
		Deletions: v.Deletions, ChangedFiles: v.ChangedFiles, Labels: v.Labels, Mergeable: v.Mergeable,
		MergeState: v.MergeState, ReviewDecision: v.ReviewDecision, Reviews: []Review{}, Checks: []Check{}, Threads: []ReviewThread{}}
	if d.Labels == nil {
		d.Labels = []Label{}
	}
	for _, r := range v.Reviews {
		d.Reviews = append(d.Reviews, Review{Author: r.Author.name(), State: r.State, At: ts(r.SubmittedAt)})
	}
	for _, r := range v.Rollup {
		ck := Check{Name: r.Name, Workflow: r.Workflow, Status: r.Status, Conclusion: r.Conclusion,
			StartedAt: ts(r.StartedAt), CompletedAt: ts(r.CompletedAt), URL: r.DetailsURL, Covered: c.runCovered(repo, r.DetailsURL)}
		if r.Typename == "StatusContext" {
			ck = Check{Name: r.Context, Conclusion: r.State, StartedAt: ts(r.StartedAt), URL: r.TargetURL}
		}
		ck.State = CheckState(r.Typename, r.Status, r.Conclusion, r.State, r.StartedAt, r.CompletedAt)
		d.Checks = append(d.Checks, ck)
	}
	d.Checked = core.ChecksNone
	if d.State == core.PROpen || len(d.Checks) > 0 {
		gating := d.gating()
		states := make([]string, len(gating))
		for i, c := range gating {
			states[i] = c.State
		}
		d.Checked, _ = c.summarize(ctx, gh, repo, states)
	}
	return d, nil
}

const threadsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 50) {
        nodes {
          isResolved isOutdated path line originalLine
          comments(first: 20) { nodes { author { login } body createdAt url } }
        }
      }
    }
  }
}`

// fetchThreads reads the unresolved review threads (the first 50) with gh api graphql.
func fetchThreads(ctx context.Context, gh ghclient.Runner, repo string, number int) ([]ReviewThread, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, fmt.Errorf("not a repository: %s", repo)
	}
	out, err := gh(ctx, "api", "graphql", "-f", "query="+threadsQuery, "-F", "owner="+owner, "-F", "name="+name, "-F", "number="+strconv.Itoa(number))
	if err != nil {
		return nil, Friendly(err)
	}
	var v struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							IsResolved   bool   `json:"isResolved"`
							IsOutdated   bool   `json:"isOutdated"`
							Path         string `json:"path"`
							Line         *int   `json:"line"`
							OriginalLine *int   `json:"originalLine"`
							Comments     struct {
								Nodes []struct {
									Author    *login    `json:"author"`
									Body      string    `json:"body"`
									CreatedAt time.Time `json:"createdAt"`
									URL       string    `json:"url"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("review threads: %w", err)
	}
	if len(v.Errors) > 0 {
		return nil, fmt.Errorf("review threads: %s", v.Errors[0].Message)
	}
	res := []ReviewThread{}
	for _, n := range v.Data.Repository.PullRequest.ReviewThreads.Nodes {
		if n.IsResolved {
			continue
		}
		rt := ReviewThread{Path: n.Path, Outdated: n.IsOutdated, Comments: []Comment{}}
		if n.Line != nil {
			rt.Line = *n.Line
		} else if n.OriginalLine != nil {
			rt.Line = *n.OriginalLine
		}
		for _, c := range n.Comments.Nodes {
			rt.Comments = append(rt.Comments, Comment{Author: c.Author.name(), Body: c.Body, At: ts(c.CreatedAt), URL: c.URL})
		}
		if len(rt.Comments) > 0 {
			rt.URL = rt.Comments[0].URL
		}
		res = append(res, rt)
	}
	return res, nil
}

// Friendly turns gh's failures the owner can fix into plain sentences.
func Friendly(err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("gh is not installed on this host")
	case strings.Contains(s, "gh auth login"):
		return errors.New("gh is not signed in on this host: run gh auth login")
	case strings.Contains(s, "Could not resolve to a PullRequest"):
		return errors.New("GitHub does not know this PR, or this host's gh cannot see it")
	}
	return err
}

// Details caches PR details for TTL (default 30 s) per URL, read with the
// client's act runner. Client.PRDetails is the one of a client.
type Details struct {
	c   *Client
	TTL time.Duration

	mu sync.Mutex
	m  map[string]Detail
}

// Get returns the cached detail of url, or reads it with its review threads.
// A failure to read the threads keeps the rest (ThreadsError).
func (c *Details) Get(ctx context.Context, url string, fresh bool) (Detail, error) {
	now := c.c.now
	ttl := c.TTL
	if ttl == 0 {
		ttl = 30 * time.Second
	}
	c.mu.Lock()
	d, ok := c.m[url]
	c.mu.Unlock()
	if ok && !fresh && now().Sub(d.FetchedAt) < ttl {
		return d, nil
	}
	d, err := c.c.fetchDetail(ctx, c.c.act, url)
	if err != nil {
		return Detail{}, err
	}
	if th, err := fetchThreads(ctx, c.c.act, d.Repo, d.Number); err != nil {
		d.ThreadsError = err.Error()
	} else {
		d.Threads = th
	}
	d.FetchedAt = now()
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]Detail{}
	}
	c.m[url] = d
	c.mu.Unlock()
	return d, nil
}

// Forget drops the cached detail of url (after a merge or a re-run).
func (c *Details) Forget(url string) {
	c.mu.Lock()
	delete(c.m, url)
	c.mu.Unlock()
}
