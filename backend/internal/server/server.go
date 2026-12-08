// Package server wires HTTP routes: /ws, /relay/<ticket>, /api/config, /healthz and the embedded SPA.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/BioHazard786/Warpdrop/backend/internal/config"
	"github.com/BioHazard786/Warpdrop/backend/internal/ice"
	"github.com/BioHazard786/Warpdrop/backend/internal/ratelimit"
	"github.com/BioHazard786/Warpdrop/backend/internal/relay"
	"github.com/BioHazard786/Warpdrop/backend/internal/signaling"
	"github.com/BioHazard786/Warpdrop/backend/internal/version"
)

const (
	maxConnsPerIP = 20
	// The nearby list holds one idle socket per open tab for as long as the tab is open, so it has its own pool:
	// otherwise a household or office behind one address would use up the transfer cap just by having tabs open.
	maxLobbyConnsPerIP = 100
)

const csp = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' https://challenges.cloudflare.com; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; " +
	"connect-src 'self' ws: wss: https://challenges.cloudflare.com; " +
	"frame-src 'self' https://challenges.cloudflare.com; worker-src 'self'; object-src 'none'; " +
	"base-uri 'self'; frame-ancestors 'self'"

type Server struct {
	cfg        config.Config
	hub        *signaling.Hub
	relay      *relay.Relay
	conns      *ratelimit.Conns
	lobby      *ratelimit.Conns // /ws?lobby=1
	up         websocket.Upgrader
	verify     *ratelimit.IP
	config     *ratelimit.IP // /api/config, which mints TURN credentials
	spa        fs.FS
	cloudflare *ice.Cloudflare
}

// New builds the handler. spa may be nil (API only).
func New(cfg config.Config, spa fs.FS) (*Server, http.Handler) {
	s := &Server{cfg: cfg, conns: ratelimit.NewConns(maxConnsPerIP), lobby: ratelimit.NewConns(maxLobbyConnsPerIP),
		verify: ratelimit.NewIP(20, 5), config: ratelimit.NewIP(60, 20), spa: spa}
	if cfg.TURNKeyID != "" && cfg.TURNKeyToken != "" {
		c := &ice.Cloudflare{KeyID: cfg.TURNKeyID, Token: cfg.TURNKeyToken}
		if cfg.TURNBudgetGB > 0 {
			if cfg.CloudflareAccountID == "" || cfg.CloudflareAPIToken == "" {
				slog.Error("TURN_BUDGET_GB needs CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN; Cloudflare TURN disabled")
			} else {
				c.AccountID, c.APIToken = cfg.CloudflareAccountID, cfg.CloudflareAPIToken
				c.Budget = int64(cfg.TURNBudgetGB) * 1_000_000_000
				c.Margin = c.Budget / 20 // 5%, covering the 30s analytics lag and poll interval
				s.cloudflare = c
			}
		} else {
			s.cloudflare = c
		}
	}
	s.up = websocket.Upgrader{ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10, CheckOrigin: s.checkOrigin}
	var tickets signaling.Tickets
	if cfg.RelayEnabled {
		s.relay = relay.New(cfg.RelayMaxMbps, cfg.RelayMaxConns, websocket.Upgrader{
			ReadBufferSize: 64 << 10, WriteBufferSize: 64 << 10, CheckOrigin: s.checkOrigin,
		})
		tickets = s.relay
	}
	s.hub = signaling.NewHub(tickets)
	if k := cfg.RateScale; k > 0 && k != 1 {
		s.hub.Create = ratelimit.NewIP(10*k, max(1, int(5*k)))
		s.hub.Join = ratelimit.NewIP(30*k, max(1, int(10*k)))
		s.hub.Relay = ratelimit.NewIP(30*k, max(1, int(10*k)))
		s.hub.Invite = ratelimit.NewIP(30*k, max(1, int(10*k)))
		s.hub.Lobby = ratelimit.NewIP(60*k, max(1, int(20*k)))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", s.serveWS)
	if s.relay != nil {
		mux.HandleFunc("GET /relay/{ticket}", s.relay.Handler)
	}
	mux.HandleFunc("GET /api/config", s.serveConfig)
	mux.HandleFunc("POST /api/verify", s.serveVerify)
	mux.HandleFunc("GET /api/ip", s.serveIP)
	mux.HandleFunc("GET /api/stats", s.serveStats)
	mux.HandleFunc("GET /.well-known/assetlinks.json", s.serveAssetLinks)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /", s.serveSPA)
	return s, mux
}

// Hub exposes the signaling hub (tests, janitor).
func (s *Server) Hub() *signaling.Hub { return s.hub }

// Janitor sweeps idle rate-limit buckets until stop is closed.
func (s *Server) Janitor(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			for _, l := range []*ratelimit.IP{s.hub.Create, s.hub.Join, s.hub.Relay, s.hub.Invite, s.hub.Lobby, s.verify, s.config} {
				l.Sweep(10 * time.Minute)
			}
		case <-stop:
			return
		}
	}
}

// Guard enforces the Cloudflare TURN egress budget until stop is closed.
func (s *Server) Guard(stop <-chan struct{}) {
	if s.cloudflare == nil || s.cloudflare.Budget <= 0 {
		return
	}
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := s.cloudflare.Enforce(ctx); err != nil && !errors.Is(err, ice.ErrBudget) {
				slog.Warn("cloudflare turn budget check failed", "err", err)
			}
			cancel()
		case <-stop:
			return
		}
	}
}

// RevokeTurn revokes any Cloudflare TURN credentials this process issued.
func (s *Server) RevokeTurn(ctx context.Context) error {
	if s.cloudflare == nil {
		return nil
	}
	return s.cloudflare.RevokeAll(ctx)
}

// checkOrigin allows no Origin (CLI), the same host, and ALLOWED_ORIGINS.
func (s *Server) checkOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, a := range s.cfg.AllowedOrigins {
		if strings.EqualFold(a, o) {
			return true
		}
	}
	slog.Warn("origin rejected", "origin", o, "host", r.Host, "path", r.URL.Path)
	return false
}

func peerHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func trustedPeer(r *http.Request, trusted []netip.Prefix) bool {
	a, err := netip.ParseAddr(peerHost(r))
	if err != nil {
		return false
	}
	for _, p := range trusted {
		if p.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

// ClientIP returns the peer IP, honoring X-Forwarded-For only when the direct peer is a trusted proxy.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host := peerHost(r)
	if len(trusted) == 0 || !trustedPeer(r, trusted) {
		return host
	}
	// walk X-Forwarded-For right to left; the first hop that is not a trusted proxy is the client
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		h := strings.TrimSpace(hops[i])
		if h == "" {
			continue
		}
		a, err := netip.ParseAddr(h)
		if err != nil {
			return h
		}
		ok := false
		for _, p := range trusted {
			if p.Contains(a.Unmap()) {
				ok = true
				break
			}
		}
		if !ok {
			return h
		}
	}
	return host
}

// native reports whether a non-browser client may act without the Turnstile cookie.
func (s *Server) native(r *http.Request) bool {
	// A browser sends Origin on a WebSocket upgrade and Sec-Fetch-* on ordinary fetches.
	// Native clients (Go, Android) send neither.
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		return false
	}
	if s.cfg.NativeToken == "" {
		return true
	}
	tok := r.Header.Get("X-Warpdrop-Token")
	if tok == "" {
		tok = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.NativeToken)) == 1
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	// A browser socket can create rooms, so require the Turnstile pass. CLI, desktop and Android
	// send no Origin; NATIVE_TOKEN can make them present a shared header instead.
	if !s.human(r) && !s.native(r) {
		http.Error(w, "human check required", http.StatusForbidden)
		return
	}
	ip := ClientIP(r, s.cfg.TrustedProxies)
	pool, max, lobby := s.conns, maxConnsPerIP, r.URL.Query().Get("lobby") == "1"
	if lobby {
		pool, max = s.lobby, maxLobbyConnsPerIP
	}
	if !pool.Acquire(ip) {
		slog.Warn("too many connections", "ip", ip, "max", max, "lobby", lobby)
		http.Error(w, "too many connections", http.StatusTooManyRequests)
		return
	}
	defer pool.Release(ip)
	conn, err := s.up.Upgrade(w, r, nil)
	if err != nil {
		slog.Debug("ws upgrade failed", "ip", ip, "err", err) // Upgrade already wrote the response
		return
	}
	c := signaling.NewClient(s.hub, conn, ip)
	c.LobbyOnly = lobby
	c.Serve()
}

func (s *Server) serveConfig(w http.ResponseWriter, r *http.Request) {
	ip := ClientIP(r, s.cfg.TrustedProxies)
	if !s.config.Allow(ip) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	human := s.human(r)
	// TURN credentials cost money, so a browser must have passed the captcha first. Native clients
	// (no Origin, optionally with NATIVE_TOKEN) may still get them; they cannot solve Turnstile.
	turnOK := human || s.native(r)
	var turn []string
	secret := ""
	if turnOK {
		turn, secret = s.cfg.TURNURLs, s.cfg.TURNSecret
	}
	c := ice.Build(s.cfg.STUNURLs, turn, secret, s.relay != nil, signaling.MaxReceivers, time.Now())
	if turnOK && s.cloudflare != nil {
		if servers, err := s.cloudflare.Servers(r.Context()); err != nil {
			if errors.Is(err, ice.ErrBudget) {
				slog.Debug("cloudflare turn paused: egress budget reached")
			} else {
				slog.Warn("cloudflare turn credentials failed", "err", err) // fall back to coturn, if configured
			}
		} else {
			c = ice.BuildWithServers(s.cfg.STUNURLs, servers, s.relay != nil, signaling.MaxReceivers)
		}
	}
	c.Version = version.Version
	payload := struct {
		ice.Config
		TurnstileSiteKey string `json:"turnstileSiteKey"`
		Human            bool   `json:"human"`
	}{Config: c, Human: human}
	if s.captchaOn() {
		payload.TurnstileSiteKey = s.cfg.TurnstileSiteKey
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Warn("config encode failed", "err", err)
	}
}

// serveIP tells the caller its own address and country, as the server sees them.
func (s *Server) serveIP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	country := ""
	if trustedPeer(r, s.cfg.TrustedProxies) { // only a proxy's country header is meaningful
		country = strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
		if country == "XX" || country == "T1" {
			country = "" // unknown, or Tor
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]string{
		"ip":      ClientIP(r, s.cfg.TrustedProxies),
		"country": country,
	})
}

func (s *Server) serveStats(w http.ResponseWriter, r *http.Request) {
	if s.cfg.StatsToken == "" {
		http.NotFound(w, r)
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.StatsToken)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	rooms, lobbies, lobbyPeers := s.hub.Stats()
	relayActive, relayTickets := int64(0), 0
	if s.relay != nil {
		relayActive, relayTickets = s.relay.Stats()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"rooms":        rooms,
		"lobbies":      lobbies,
		"lobbyPeers":   lobbyPeers,
		"wsConns":      s.conns.Total(),
		"lobbyConns":   s.lobby.Total(),
		"relayActive":  relayActive,
		"relayTickets": relayTickets,
	})
}

// serveAssetLinks lets Android verify that this domain's /r/ links belong to the app (Digital Asset Links).
func (s *Server) serveAssetLinks(w http.ResponseWriter, r *http.Request) {
	if len(s.cfg.AndroidCertSHA256) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = json.NewEncoder(w).Encode([]any{map[string]any{
		"relation": []string{"delegate_permission/common.handle_all_urls"},
		"target": map[string]any{
			"namespace":                "android_app",
			"package_name":             s.cfg.AndroidPackage,
			"sha256_cert_fingerprints": s.cfg.AndroidCertSHA256,
		},
	}})
}

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if s.spa == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if strings.HasPrefix(name, "api/") || strings.HasPrefix(name, "relay/") || name == "ws" {
		http.NotFound(w, r) // never serve the SPA for backend paths
		return
	}
	if st, err := fs.Stat(s.spa, name); err != nil || st.IsDir() {
		if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
			http.NotFound(w, r) // a missing asset must 404, not return HTML
			return
		}
		name = "index.html" // client-side route
	}
	if strings.HasPrefix(name, "assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if name == "sw.js" {
		h.Set("Service-Worker-Allowed", "/")
	}
	http.ServeFileFS(w, r, s.spa, name)
}
