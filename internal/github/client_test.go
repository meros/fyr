package github

import (
	"context"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// testClient is a client with fresh caches and no meter or budget; a test
// names the runner of each call it makes.
func testClient() *Client { return newClient(nil, nil, nil, nil) }

// clientOn is a client whose calls all go to gh, at the clock now (nil:
// time.Now), with no meter or budget.
func clientOn(gh ghclient.Runner, now func() time.Time) *Client { return newClient(gh, gh, nil, now) }

// fetchPR is fetch without the number of failed checks.
func (c *Client) fetchPR(ctx context.Context, gh ghclient.Runner, url string) (core.PR, error) {
	p, _, err := c.fetch(ctx, gh, url)
	return p, err
}
