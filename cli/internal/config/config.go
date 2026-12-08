// Package config resolves which WarpDrop server to talk to and fetches its WebRTC settings.
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

const DefaultServer = "https://drop.warplabs.info"

// Config is what the user chose on the command line.
type Config struct {
	Server     string // base URL, e.g. https://drop.warplabs.info or http://localhost:8080
	ForceRelay bool   // skip WebRTC and use the encrypted relay
}

// Resolve applies precedence: flag > WARPDROP_SERVER env > default. A bare domain means https.
// The CLI saves a server with `warpdrop config set server`; loadConfig in cmd feeds that in via Pick.
func Resolve(flag string, forceRelay bool) (Config, error) {
	s := flag
	if s == "" {
		s = os.Getenv("WARPDROP_SERVER")
	}
	if s == "" {
		s = DefaultServer
	}
	server, err := NormalizeServer(s)
	if err != nil {
		return Config{}, err
	}
	return Config{Server: server, ForceRelay: forceRelay}, nil
}

// NormalizeServer validates a server address. A bare domain means https.
func NormalizeServer(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid server %q (want https://host or host)", s)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// WSURL returns the websocket URL for a server path, e.g. "/ws", "/ws?lobby=1" or "/relay/<ticket>".
func (c Config) WSURL(path string) string {
	u, _ := url.Parse(c.Server)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	path, u.RawQuery, _ = strings.Cut(path, "?")
	u.Path = path
	return u.String()
}

// ShareLink is the web link for a room; the secret travels in the fragment, which browsers never send.
func (c Config) ShareLink(roomID, secret string) string {
	return fmt.Sprintf("%s/r/%s#%s", c.Server, roomID, secret)
}

// Server is the server's /api/config response.
type Server struct {
	V          int `json:"v"`
	ICEServers []struct {
		URLs       []string `json:"urls"`
		Username   string   `json:"username"`
		Credential string   `json:"credential"`
	} `json:"iceServers"`
	Relay        bool   `json:"relay"`
	MaxReceivers int    `json:"maxReceivers"`
	Version      string `json:"version"` // empty on servers older than 2.1
}

// ICE returns the server's ICE servers. With turn false the TURN entries are left out, so the
// first attempt cannot be relayed and a direct path wins whenever one exists.
func (s Server) ICE(turn bool) []webrtc.ICEServer {
	out := make([]webrtc.ICEServer, 0, len(s.ICEServers))
	for _, i := range s.ICEServers {
		if !turn && allTURN(i.URLs) {
			continue
		}
		out = append(out, webrtc.ICEServer{URLs: i.URLs, Username: i.Username, Credential: i.Credential})
	}
	return out
}

// HasTurn reports whether the server offered TURN at all.
func (s Server) HasTurn() bool {
	for _, i := range s.ICEServers {
		if allTURN(i.URLs) {
			return true
		}
	}
	return false
}

// allTURN is true when every URL of an entry is TURN; an entry with any other URL is kept, the
// same rule the browser uses.
func allTURN(urls []string) bool {
	if len(urls) == 0 {
		return false
	}
	for _, u := range urls {
		l := strings.ToLower(u)
		if !strings.HasPrefix(l, "turn:") && !strings.HasPrefix(l, "turns:") {
			return false
		}
	}
	return true
}

// Fetch loads the server's settings. A server too old to have /api/config is an error: v1 servers cannot speak protocol v2.
func (c Config) Fetch(ctx context.Context) (Server, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+"/api/config", nil)
	if err != nil {
		return Server{}, err
	}
	if t := os.Getenv("WARPDROP_TOKEN"); t != "" { // NATIVE_TOKEN: get the TURN-bearing config
		req.Header.Set("X-Warpdrop-Token", t)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Server{}, fmt.Errorf("cannot reach %s: %w", c.Server, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Server{}, fmt.Errorf("%s answered %d for /api/config (is it a WarpDrop v2 server?)", c.Server, resp.StatusCode)
	}
	var s Server
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&s); err != nil || s.V != 2 {
		return Server{}, fmt.Errorf("%s is not a WarpDrop v2 server", c.Server)
	}
	return s, nil
}
