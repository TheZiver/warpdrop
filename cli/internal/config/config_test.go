package config

import (
	"encoding/json"
	"testing"
)

func loadServer(t *testing.T, raw string) Server {
	t.Helper()
	var s Server
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// A first attempt must not contain TURN: a TURN pair usually wins the ICE race, so offering it up
// front would relay transfers that could have gone direct.
func TestICEDropsTurnOnTheFirstAttempt(t *testing.T) {
	s := loadServer(t, `{"v":2,"iceServers":[
		{"urls":["stun:a:3478","stun:b:3478"]},
		{"urls":["turn:t:3478?transport=udp","turns:t:5349"],"username":"u","credential":"c"},
		{"urls":["stun:c:443","turn:d:3478"]}
	]}`)
	if !s.HasTurn() {
		t.Fatal("HasTurn must see the TURN entry")
	}
	direct := s.ICE(false)
	if len(direct) != 2 || len(direct[0].URLs) != 2 || direct[0].Credential != "" {
		t.Fatalf("direct attempt: %+v", direct)
	}
	// an entry that also has a STUN URL is kept, the same rule the browser uses
	if len(direct[1].URLs) != 2 || direct[1].URLs[1] != "turn:d:3478" {
		t.Fatalf("mixed entry: %+v", direct[1])
	}
	all := s.ICE(true)
	if len(all) != 3 || all[1].Username != "u" || all[1].Credential != "c" {
		t.Fatalf("retry with TURN: %+v", all)
	}
}

func TestICEStunOnly(t *testing.T) {
	s := loadServer(t, `{"v":2,"iceServers":[{"urls":["stun:a"]}]}`)
	if s.HasTurn() {
		t.Fatal("no TURN entry must report false")
	}
	if len(s.ICE(false)) != 1 || len(s.ICE(true)) != 1 {
		t.Fatal("a STUN-only server looks the same either way")
	}
}
