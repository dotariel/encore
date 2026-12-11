package enrich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// client gets JSON with a User-Agent, waiting at least gap between requests to one host
// and retrying once, after a second, when the host is busy.
type client struct {
	http      *http.Client
	userAgent string
	gap       time.Duration
	mu        sync.Mutex
	last      time.Time
}

func (c *client) getJSON(ctx context.Context, url string, into any) (int, error) {
	for attempt := 0; ; attempt++ {
		c.wait(ctx)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode == http.StatusServiceUnavailable && attempt == 0 {
			resp.Body.Close()
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, nil
		}
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			return 0, fmt.Errorf("reading %s: %w", req.URL.Host, err)
		}
		return resp.StatusCode, nil
	}
}

func (c *client) wait(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.gap - time.Since(c.last); d > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
	c.last = time.Now()
}
