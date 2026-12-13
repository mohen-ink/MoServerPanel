package security

import (
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestIPNormalizationAndValidation(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"203.0.113.5", "203.0.113.5", true},
		{"203.0.113.5:54321", "203.0.113.5", true},
		{"::ffff:203.0.113.5", "203.0.113.5", true},
		{"[::ffff:203.0.113.5]:3389", "203.0.113.5", true},
		{"2001:db8::1", "2001:db8::1", true},
		{"[2001:db8::1]:443", "2001:db8::1", true},
		{"-", "", false},
		{"LOCAL", "", false},
		{"not-an-ip", "", false},
	}
	for _, tc := range cases {
		_, got, ok := NormalizeIP(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeIP(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}

	if _, _, err := NormalizeTarget("0.0.0.0/0"); err == nil {
		t.Error("expected 0.0.0.0/0 to be rejected")
	}
	if _, _, err := NormalizeTarget("::/0"); err == nil {
		t.Error("expected ::/0 to be rejected")
	}
	if got, isCIDR, err := NormalizeTarget("198.51.100.42/24"); err != nil || !isCIDR || got != "198.51.100.0/24" {
		t.Errorf("NormalizeTarget CIDR = (%q, %v, %v), want (198.51.100.0/24, true, nil)", got, isCIDR, err)
	}
}

func TestPanelBanLifecycle(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Security.Panel.MaxRetry = 2
		c.Security.Panel.FindTimeSeconds = 60
		c.Security.Panel.BanDurationSeconds = 120
		c.Security.Panel.FirewallSync = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	mgr := NewManager(store, nil)
	mgr.nowFn = func() time.Time { return now }
	const ip = "198.51.100.77"
	fail := func() bool {
		banned, _ := mgr.RecordFailure("panel", ip, "admin", "panel", "")
		return banned
	}
	if fail() {
		t.Fatal("first attempt triggered a ban")
	}
	now = now.Add(61 * time.Second)
	if fail() {
		t.Fatal("attempt outside the window counted toward a ban")
	}
	mgr.RecordSuccess("panel", ip, "admin")
	if fail() || !fail() {
		t.Fatal("expected exactly two failures after a successful login to trigger a ban")
	}

	bans := mgr.ListBans("panel")
	if len(bans) != 1 || bans[0].Target != ip || bans[0].FailCount != 2 || bans[0].FirewallOn {
		t.Fatalf("unexpected panel bans: %+v", bans)
	}
	if banned, remaining := mgr.IsBanned("panel", ip); !banned || remaining != 2*time.Minute {
		t.Fatalf("unexpected ban: %v, remaining %v", banned, remaining)
	}
	now = now.Add(2 * time.Minute)
	if len(mgr.ListActiveBanEntries("panel")) != 0 || mgr.PruneExpired(true) != 1 || len(store.ListSecurityBans()) != 0 {
		t.Fatal("expired ban was not removed")
	}
}
