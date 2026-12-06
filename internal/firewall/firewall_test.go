package firewall

import (
	"context"
	"testing"

	"win-server-panel/internal/config"
)

func TestRemoveNonExistentWinRuleSucceeds(t *testing.T) {
	mgr := NewManager(nil)
	if err := mgr.removeWinRule(context.Background(), "MSP-nonexistent-unit-test-rule"); err != nil {
		t.Fatalf("removeWinRule on non-existent rule should not fail, got: %v", err)
	}
}

func TestFirewallValidation(t *testing.T) {
	validPorts := []string{"80", "443", "8000-8010", "80,443,8080-8090"}
	for _, p := range validPorts {
		if _, err := ValidatePortSpec(p); err != nil {
			t.Errorf("expected valid port %q, got err: %v", p, err)
		}
	}

	invalidPorts := []string{"", "0", "65536", "9000-8000", "80; calc.exe", "abc"}
	for _, p := range invalidPorts {
		if _, err := ValidatePortSpec(p); err == nil {
			t.Errorf("expected invalid port %q to fail", p)
		}
	}

	validAddrs := []string{"", "Any", "*", "192.168.1.10", "10.0.0.0/24, 1.2.3.4"}
	for _, a := range validAddrs {
		if _, err := ValidateRemoteAddress(a); err != nil {
			t.Errorf("expected valid addr %q, got err: %v", a, err)
		}
	}

	invalidAddrs := []string{"999.999.1.1", "10.0.0.0/99", "1.2.3.4; whoami"}
	for _, a := range invalidAddrs {
		if _, err := ValidateRemoteAddress(a); err == nil {
			t.Errorf("expected invalid addr %q to fail", a)
		}
	}

	if !portMatchesSpec(8085, "80,8080-8090") {
		t.Error("expected 8085 to match 80,8080-8090")
	}
	if portMatchesSpec(8085, "80,443") {
		t.Error("expected 8085 not to match 80,443")
	}
}

func TestHasPublicAllowRuleAndEnsureDedup(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = store.SaveFirewallRules(func(_ []config.FirewallRule) ([]config.FirewallRule, error) {
		return []config.FirewallRule{
			{ID: "1", Protocol: "TCP", Port: "80,443", Action: "Allow", RemoteAddress: "Any", Enabled: true},
			{ID: "2", Protocol: "Any", Port: "8000-8010", Action: "Allow", RemoteAddress: "*", Enabled: true},
			{ID: "3", Protocol: "TCP", Port: "9000", Action: "Allow", RemoteAddress: "192.168.1.10", Enabled: true},
			{ID: "4", Protocol: "TCP", Port: "9001", Action: "Allow", RemoteAddress: "Any", Enabled: false},
			{ID: "5", Protocol: "UDP", Port: "9002", Action: "Allow", RemoteAddress: "Any", Enabled: true},
			{ID: "6", Protocol: "TCP", Port: "9003", Action: "Block", RemoteAddress: "Any", Enabled: true},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(store)

	for _, p := range []int{80, 443, 8005} {
		if !mgr.HasPublicAllowRule("TCP", p) {
			t.Errorf("expected TCP %d to be publicly allowed", p)
		}
	}
	for _, p := range []int{9000, 9001, 9002, 9003, 8080} {
		if mgr.HasPublicAllowRule("TCP", p) {
			t.Errorf("expected TCP %d NOT to be publicly allowed", p)
		}
	}

	// Already covered ports should return (false, nil) without invoking PowerShell
	created, err := mgr.EnsureTCPPortAllowed(context.Background(), 443, "Nginx-test-443", "test")
	if err != nil || created {
		t.Fatalf("expected already allowed port 443 to return (false, nil), got created=%v err=%v", created, err)
	}
	created, err = mgr.EnsureTCPPortAllowed(context.Background(), 8005, "Nginx-test-8005", "test")
	if err != nil || created {
		t.Fatalf("expected range-covered port 8005 to return (false, nil), got created=%v err=%v", created, err)
	}
}
