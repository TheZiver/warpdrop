package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/BioHazard786/Warpdrop/backend/internal/config"
)

func TestHumanPass(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	pass := mintHumanPass("secret", now)
	if !validHumanPass("secret", pass, now.Add(time.Hour)) {
		t.Fatal("a fresh pass must be valid")
	}
	if validHumanPass("secret", pass, now.Add(humanTTL+time.Millisecond)) {
		t.Fatal("a pass must expire")
	}
	if validHumanPass("other", pass, now) {
		t.Fatal("a pass must not survive a secret change")
	}
	if validHumanPass("secret", pass+"x", now) {
		t.Fatal("an edited signature must fail")
	}
	for _, bad := range []string{"", "no-dot", "1.", ".abc", "nope.abc"} {
		if validHumanPass("secret", bad, now) {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func TestVerifyDisabled(t *testing.T) {
	e := setup(t, nil)
	resp, err := http.Post(e.ts.URL+"/api/verify", "application/json", strings.NewReader(`{"token":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disabled verify: %d", resp.StatusCode)
	}
	var cfg struct {
		TurnstileSiteKey string `json:"turnstileSiteKey"`
		Human            bool   `json:"human"`
	}
	r, err := http.Get(e.ts.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.TurnstileSiteKey != "" || !cfg.Human {
		t.Fatalf("disabled captcha must leave the site open: %+v", cfg)
	}
}

func TestVerifyAndSocketGate(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("remoteip") != "" {
			t.Error("remoteip must be omitted: a resolved proxy address makes Turnstile reject the token")
		}
		ok := r.Form.Get("secret") == "s3cret" && r.Form.Get("response") == "good"
		_ = json.NewEncoder(w).Encode(map[string]bool{"success": ok})
	}))
	defer fake.Close()
	old := turnstileVerifyURL
	turnstileVerifyURL = fake.URL
	defer func() { turnstileVerifyURL = old }()

	e := setup(t, func(c *config.Config) {
		c.TurnstileSiteKey = "site"
		c.TurnstileSecret = "s3cret"
	})
	wsURL := "ws" + strings.TrimPrefix(e.ts.URL, "http") + "/ws"

	// No pass: a browser socket (Origin set) is refused before the upgrade.
	browser := http.Header{}
	browser.Set("Origin", e.ts.URL)
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, browser); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("an unverified browser socket must be refused (err=%v)", err)
	}
	// A native client sends no Origin and is allowed; NATIVE_TOKEN can tighten that.
	native, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("a native socket must pass the browser challenge: %v", err)
	}
	_ = native.Close()

	// A rejected token mints nothing.
	resp, err := http.Post(e.ts.URL+"/api/verify", "application/json", strings.NewReader(`{"token":"bad"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad token: %d", resp.StatusCode)
	}

	// A good token mints the signed cookie.
	resp, err = http.Post(e.ts.URL+"/api/verify", "application/json", strings.NewReader(`{"token":"good"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("good token: %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != humanCookie || !cookies[0].HttpOnly {
		t.Fatalf("bad cookie: %+v", cookies)
	}

	// The pass opens the socket.
	h := http.Header{}
	h.Set("Cookie", cookies[0].Name+"="+cookies[0].Value)
	c, _, err := websocket.DefaultDialer.Dial(wsURL, h)
	if err != nil {
		t.Fatalf("a signed pass must open the socket: %v", err)
	}
	_ = c.Close()

	// And /api/config reports the pass and the public key.
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/config", nil)
	req.Header = h
	cr, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer cr.Body.Close()
	var cfg struct {
		TurnstileSiteKey string `json:"turnstileSiteKey"`
		Human            bool   `json:"human"`
	}
	if err := json.NewDecoder(cr.Body).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.TurnstileSiteKey != "site" || !cfg.Human {
		t.Fatalf("config: %+v", cfg)
	}
}

func TestNativeTokenAndTurnGate(t *testing.T) {
	e := setup(t, func(c *config.Config) {
		c.TurnstileSiteKey, c.TurnstileSecret = "site", "s3cret"
		c.NativeToken = "tok"
		c.TURNURLs, c.TURNSecret = []string{"turn:t.example:3478"}, "coturn"
	})
	wsURL := "ws" + strings.TrimPrefix(e.ts.URL, "http") + "/ws"

	// Native without the shared header is refused; with it, allowed.
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a native socket without NATIVE_TOKEN must be refused (err=%v)", err)
	}
	h := http.Header{}
	h.Set("X-Warpdrop-Token", "tok")
	c, _, err := websocket.DefaultDialer.Dial(wsURL, h)
	if err != nil {
		t.Fatalf("a native socket with NATIVE_TOKEN must pass: %v", err)
	}
	_ = c.Close()

	// TURN credentials cost money: a browser must pass the captcha first.
	hasTurn := func(h http.Header) bool {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/config", nil)
		req.Header = h
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var cfg struct {
			ICEServers []struct{ URLs []string } `json:"iceServers"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
			t.Fatal(err)
		}
		for _, s := range cfg.ICEServers {
			for _, u := range s.URLs {
				if strings.HasPrefix(u, "turn:") || strings.HasPrefix(u, "turns:") {
					return true
				}
			}
		}
		return false
	}
	browser := http.Header{}
	browser.Set("Sec-Fetch-Mode", "cors")
	if hasTurn(browser) {
		t.Fatal("a browser without a human pass must not get TURN credentials")
	}
	if !hasTurn(h) {
		t.Fatal("a native client with NATIVE_TOKEN must still get TURN credentials")
	}
}
