package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Human check (Cloudflare Turnstile), ported from TALK_P2P: a token is verified once and exchanged
// for an HMAC-signed cookie, so one page visit keeps reconnects working. With either key unset the
// check is disabled rather than locking everyone out.

const (
	humanCookie = "human"
	humanTTL    = 12 * time.Hour
)

// var so tests can point it at a fake siteverify.
var turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var verifyClient = &http.Client{Timeout: 10 * time.Second}

func (s *Server) captchaOn() bool {
	return s.cfg.TurnstileSiteKey != "" && s.cfg.TurnstileSecret != ""
}

// human reports whether the request already carries a valid signed pass. Disabled means everyone passes.
func (s *Server) human(r *http.Request) bool {
	if !s.captchaOn() {
		return true
	}
	c, err := r.Cookie(humanCookie)
	if err != nil {
		return false
	}
	return validHumanPass(s.cfg.TurnstileSecret, c.Value, time.Now())
}

func humanSignature(secret, expiry string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(expiry))
	return hex.EncodeToString(m.Sum(nil))
}

// mintHumanPass returns "<expiry>.<signature>", expiry in unix milliseconds.
func mintHumanPass(secret string, now time.Time) string {
	exp := strconv.FormatInt(now.Add(humanTTL).UnixMilli(), 10)
	return exp + "." + humanSignature(secret, exp)
}

func validHumanPass(secret, pass string, now time.Time) bool {
	exp, sig, ok := strings.Cut(pass, ".")
	if !ok || sig == "" {
		return false
	}
	until, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || until < now.UnixMilli() {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(humanSignature(secret, exp)))
}

func secureRequest(r *http.Request, trusted []netip.Prefix) bool {
	// X-Forwarded-Proto is set by the proxy; trust it only from a peer we already trust.
	return r.TLS != nil || (trustedPeer(r, trusted) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// serveVerify exchanges a Turnstile token for a signed pass cookie.
func (s *Server) serveVerify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.checkOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if !s.captchaOn() {
		_, _ = w.Write([]byte(`{"ok":true}`)) // disabled (local dev)
		return
	}
	ip := ClientIP(r, s.cfg.TrustedProxies)
	if !s.verify.Allow(ip) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil || body.Token == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	// No remoteip: behind Cloudflare WARP (or a misconfigured trusted-proxy list) the resolved
	// address can be the proxy's ::1, and Turnstile rejects a token whose IP does not match.
	form := url.Values{"secret": {s.cfg.TurnstileSecret}, "response": {body.Token}}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, turnstileVerifyURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		http.Error(w, "verify unavailable", http.StatusBadGateway)
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := verifyClient.Do(req)
	if err != nil {
		slog.Warn("turnstile verify failed", "err", err)
		http.Error(w, "verify unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	var check struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&check)
	if !check.Success {
		slog.Warn("turnstile rejected token", "errors", check.ErrorCodes)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"ok":false}`))
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     humanCookie,
		Value:    mintHumanPass(s.cfg.TurnstileSecret, time.Now()),
		Path:     "/",
		MaxAge:   int(humanTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secureRequest(r, s.cfg.TrustedProxies),
	})
	_, _ = w.Write([]byte(`{"ok":true}`))
}
