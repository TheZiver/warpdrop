package ice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	cloudflareBaseURL = "https://rtc.live.cloudflare.com"
	cloudflareGraphQL = "https://api.cloudflare.com/client/v4/graphql"
	usageTTL          = 30 * time.Second
)

// ErrBudget means the TURN egress budget is reached; callers should fall back to the relay.
var ErrBudget = errors.New("cloudflare turn: egress budget reached")

// Cloudflare mints short-lived TURN credentials from a Cloudflare Realtime TURN key.
// The key id and secret stay on the server; clients only ever see the username and credential.
// When Budget is set it also polls usage and revokes credentials before the limit is crossed.
type Cloudflare struct {
	KeyID   string
	Token   string
	BaseURL string // overridden in tests
	TTL     time.Duration
	Client  *http.Client

	// Optional rolling 30-day egress guard. Budget and Margin are bytes; zero Budget disables it.
	AccountID string
	APIToken  string
	GraphQL   string // overridden in tests
	Budget    int64
	Margin    int64
	Now       func() time.Time

	mu      sync.Mutex
	cached  []Server
	expires time.Time

	issued  []issuedCred
	used    int64
	checked time.Time
	blocked bool
}

type issuedCred struct {
	username string
	expires  time.Time
}

func (c *Cloudflare) Servers(ctx context.Context) ([]Server, error) {
	if c.Budget > 0 {
		if err := c.checkBudget(ctx); err != nil {
			return nil, err
		}
	}
	now := c.now()
	c.mu.Lock()
	if len(c.cached) > 0 && now.Before(c.expires) {
		out := c.cached
		c.mu.Unlock()
		return out, nil
	}
	ttl := c.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	c.mu.Unlock()

	body, err := json.Marshal(map[string]int{"ttl": int(ttl.Seconds())})
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/v1/turn/keys/%s/credentials/generate-ice-servers", c.baseURL(), url.PathEscape(c.KeyID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cloudflare turn: %s", resp.Status)
	}
	var out struct {
		ICEServers []Server `json:"iceServers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.ICEServers) == 0 {
		return nil, fmt.Errorf("cloudflare turn: no iceServers in response")
	}
	now = c.now()
	c.mu.Lock()
	for _, s := range out.ICEServers {
		if s.Username != "" {
			c.issued = append(c.issued, issuedCred{username: s.Username, expires: now.Add(ttl)})
		}
	}
	c.cached = out.ICEServers
	// Refresh well before expiry, so a slow API call never hands out dead credentials.
	c.expires = now.Add(ttl / 2)
	c.mu.Unlock()
	return out.ICEServers, nil
}

// Enforce checks usage and revokes outstanding credentials when the budget is reached.
// Call it periodically so a transfer cannot keep spending while nobody loads a page.
func (c *Cloudflare) Enforce(ctx context.Context) error {
	return c.checkBudget(ctx)
}

// RevokeAll revokes every credential this process issued. Call it on shutdown so a
// restart does not leave usable credentials behind.
func (c *Cloudflare) RevokeAll(ctx context.Context) error {
	return c.revokeAll(ctx)
}

func (c *Cloudflare) checkBudget(ctx context.Context) error {
	if c.Budget <= 0 {
		return nil
	}
	now := c.now()
	c.mu.Lock()
	c.pruneIssuedLocked(now)
	fresh := !c.checked.IsZero() && now.Sub(c.checked) < usageTTL
	c.mu.Unlock()
	if !fresh {
		used, err := c.usage(ctx, now) // network call: never under c.mu
		if err != nil {
			return err
		}
		c.mu.Lock()
		c.used, c.checked = used, now
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.pruneIssuedLocked(now)
	over := c.used+c.Margin >= c.Budget
	c.blocked = over
	if !over {
		c.mu.Unlock()
		return nil
	}
	c.cached = nil
	needRevoke := len(c.issued) > 0
	c.mu.Unlock()
	if needRevoke {
		if err := c.revokeAll(ctx); err != nil {
			return fmt.Errorf("%w: %v", ErrBudget, err)
		}
	}
	return ErrBudget
}

func (c *Cloudflare) usage(ctx context.Context, now time.Time) (int64, error) {
	const query = `query($account: String!, $from: Date!, $to: Date!) {
  viewer {
    accounts(filter: {accountTag: $account}) {
      callsTurnUsageAdaptiveGroups(limit: 1000, filter: {date_geq: $from, date_leq: $to}) {
        sum { egressBytes }
      }
    }
  }
}`
	u := now.UTC()
	body, err := json.Marshal(map[string]any{
		"query": query,
		"variables": map[string]string{
			"account": c.AccountID,
			// 30 days back, plus today: a full Cloudflare billing period is 30 days.
			"from": u.AddDate(0, 0, -30).Format("2006-01-02"),
			"to":   u.Format("2006-01-02"),
		},
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.graphQLURL(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("cloudflare turn usage: %s", resp.Status)
	}
	var out struct {
		Data struct {
			Viewer struct {
				Accounts []struct {
					Groups []struct {
						Sum struct {
							EgressBytes int64 `json:"egressBytes"`
						} `json:"sum"`
					} `json:"callsTurnUsageAdaptiveGroups"`
				} `json:"accounts"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	if len(out.Errors) > 0 {
		return 0, fmt.Errorf("cloudflare turn usage: %s", out.Errors[0].Message)
	}
	if len(out.Data.Viewer.Accounts) == 0 {
		return 0, fmt.Errorf("cloudflare turn usage: account %q not found", c.AccountID)
	}
	var total int64
	for _, a := range out.Data.Viewer.Accounts {
		for _, g := range a.Groups {
			total += g.Sum.EgressBytes
		}
	}
	return total, nil
}

func (c *Cloudflare) revokeAll(ctx context.Context) error {
	c.mu.Lock()
	creds := append([]issuedCred(nil), c.issued...)
	c.mu.Unlock()
	if len(creds) == 0 {
		return nil
	}
	var firstErr error
	revoked := map[string]bool{}
	for _, cred := range creds {
		if err := c.revoke(ctx, cred.username); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		revoked[cred.username] = true
	}
	if len(revoked) > 0 {
		c.mu.Lock()
		kept := c.issued[:0]
		for _, cred := range c.issued {
			if !revoked[cred.username] {
				kept = append(kept, cred)
			}
		}
		c.issued = kept
		c.mu.Unlock()
	}
	return firstErr
}

func (c *Cloudflare) revoke(ctx context.Context, username string) error {
	u := fmt.Sprintf("%s/v1/turn/keys/%s/credentials/%s/revoke", c.baseURL(), url.PathEscape(c.KeyID), url.PathEscape(username))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("cloudflare turn revoke: %s", resp.Status)
	}
	return nil
}

func (c *Cloudflare) pruneIssuedLocked(now time.Time) {
	kept := c.issued[:0]
	for _, cred := range c.issued {
		if now.Before(cred.expires) {
			kept = append(kept, cred)
		}
	}
	c.issued = kept
}

func (c *Cloudflare) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Cloudflare) baseURL() string {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return cloudflareBaseURL
	}
	return base
}

func (c *Cloudflare) graphQLURL() string {
	if c.GraphQL != "" {
		return c.GraphQL
	}
	return cloudflareGraphQL
}

func (c *Cloudflare) httpClient() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 5 * time.Second}
}
