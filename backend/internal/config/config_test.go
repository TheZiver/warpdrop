package config

import (
	"net/netip"
	"testing"
)

func TestScale(t *testing.T) {
	for in, want := range map[string]float64{"": 1, "x": 1, "0": 1, "-2": 1, "5000": 1, "2.5": 2.5, "100": 100} {
		if got := scale(in); got != want {
			t.Errorf("scale(%q) = %v, want %v", in, got, want)
		}
	}
}

// With nothing set, a host proxy on loopback or Docker's bridge must still be trusted after a deploy
// that forgets TRUSTED_PROXIES; otherwise every client looks like ::1 and shares one Nearby lobby.
func TestTrustedProxiesDefaultCoversLoopbackAndBridge(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")
	c := Load()
	for _, addr := range []string{"127.0.0.1", "::1", "172.17.0.1"} {
		a := netip.MustParseAddr(addr)
		ok := false
		for _, p := range c.TrustedProxies {
			ok = ok || p.Contains(a)
		}
		if !ok {
			t.Fatalf("%s must be trusted by default, got %v", addr, c.TrustedProxies)
		}
	}
}

func TestTrustedProxiesOverride(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8")
	if got := Load().TrustedProxies; len(got) != 1 || got[0] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Fatalf("override ignored: %v", got)
	}
}
