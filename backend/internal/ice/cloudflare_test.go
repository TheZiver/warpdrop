package ice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCloudflareServers(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/turn/keys/key-id/credentials/generate-ice-servers" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Errorf("auth: %q", got)
		}
		var body struct {
			TTL int `json:"ttl"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("body: %v", err)
		} else if body.TTL != 3600 {
			t.Errorf("ttl: %d", body.TTL)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"iceServers":[{"urls":["turn:turn.cloudflare.com:3478?transport=udp"],"username":"u","credential":"c"}]}`))
	}))
	defer srv.Close()

	c := &Cloudflare{KeyID: "key-id", Token: "token", BaseURL: srv.URL, TTL: time.Hour}
	servers, err := c.Servers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].Username != "u" || servers[0].URLs[0] != "turn:turn.cloudflare.com:3478?transport=udp" {
		t.Fatalf("servers: %+v", servers)
	}
	if _, err := c.Servers(context.Background()); err != nil { // second call must come from the cache
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestCloudflareServersError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := &Cloudflare{KeyID: "k", Token: "t", BaseURL: srv.URL}
	if _, err := c.Servers(context.Background()); err == nil {
		t.Fatal("want an error for a rejected key")
	}
}

func TestCloudflareBudget(t *testing.T) {
	var (
		mu      sync.Mutex
		usage   int64 = 500
		minted        = 0
		queries       = 0
		revoked []string
	)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/graphql":
			queries++
			var body struct {
				Variables map[string]string `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("body: %v", err)
			}
			v := body.Variables
			if v["account"] != "acct" {
				t.Errorf("variables: %+v", v)
			}
			if queries == 1 && (v["from"] != "2026-11-15" || v["to"] != "2026-12-15") {
				t.Errorf("first query range: %+v", v)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"viewer": map[string]any{"accounts": []any{
					map[string]any{"callsTurnUsageAdaptiveGroups": []any{
						map[string]any{"sum": map[string]any{"egressBytes": usage}},
					}},
				}}},
			})
		case strings.HasSuffix(r.URL.Path, "/credentials/generate-ice-servers"):
			minted++
			_ = json.NewEncoder(w).Encode(map[string]any{"iceServers": []any{
				map[string]any{"urls": []string{"turn:x"}, "username": fmt.Sprintf("u%d", minted), "credential": "c"},
			}})
		case strings.HasSuffix(r.URL.Path, "/revoke"):
			revoked = append(revoked, path.Base(path.Dir(r.URL.Path)))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := &Cloudflare{
		KeyID: "key-id", Token: "secret", BaseURL: srv.URL, GraphQL: srv.URL + "/graphql",
		AccountID: "acct", APIToken: "api", Budget: 1000, Margin: 100, Now: func() time.Time { return now },
	}
	if _, err := c.Servers(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	usage = 950
	mu.Unlock()
	now = now.Add(31 * time.Second) // let the usage cache expire
	if err := c.Enforce(context.Background()); !errors.Is(err, ErrBudget) {
		t.Fatalf("Enforce = %v, want ErrBudget", err)
	}
	mu.Lock()
	gotRevoked := append([]string(nil), revoked...)
	gotMinted := minted
	mu.Unlock()
	if len(gotRevoked) != 1 || gotRevoked[0] != "u1" {
		t.Fatalf("revoked = %v", gotRevoked)
	}
	if _, err := c.Servers(context.Background()); !errors.Is(err, ErrBudget) {
		t.Fatalf("Servers = %v, want ErrBudget", err)
	}
	if gotMinted != 1 {
		t.Fatalf("minted = %d, want 1", gotMinted)
	}

	// Usage falling out of the rolling window clears the block.
	now = now.Add(31 * time.Second)
	mu.Lock()
	usage = 0
	mu.Unlock()
	if _, err := c.Servers(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotMinted = minted
	mu.Unlock()
	if gotMinted != 2 {
		t.Fatalf("minted = %d after usage dropped, want 2", gotMinted)
	}
}
