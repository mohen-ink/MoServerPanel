package firewall

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func testRule() config.FirewallRule {
	return config.FirewallRule{ID: "0123456789ab", WinRuleName: "MSP-0123456789ab", Backend: "nftables", Enabled: true, Protocol: "Any", Port: "8080,8082-8085", RemoteAddress: "192.0.2.1,2001:db8::/32", Action: "Block"}
}

func TestNFTBatch(t *testing.T) {
	rule := testRule()
	if err := validateBackend(&rule, rule.Backend); err != nil {
		t.Fatal(err)
	}
	batch, err := nftBatch(change{Next: &rule}, "")
	if err != nil || strings.Count(batch, "insert rule") != 8 || !strings.Contains(batch, `ip6 saddr 2001:db8::/32 udp dport 8082-8085 drop comment "MSP-0123456789ab"`) {
		t.Fatal(batch, err)
	}
	output := "tcp dport 8080 drop comment \"MSP-0123456789ab\" # handle 11\ntcp dport 80 accept comment \"user\" # handle 12"
	rule.Enabled = false
	batch, err = nftBatch(change{Next: &rule}, output)
	if err != nil || batch != "delete rule inet mo_server_panel input handle 11\n" {
		t.Fatal(batch, err)
	}
	if validateBackend(&rule, "ufw") == nil {
		t.Fatal("backend switch accepted")
	}
	rule.RemoteAddress = "fe80::1%eth0"
	if validateBackend(&rule, "nftables") == nil {
		t.Fatal("scoped address accepted")
	}
}

func TestBackendLimits(t *testing.T) {
	for _, backend := range []string{"ufw", "firewalld"} {
		rule := testRule()
		rule.Backend = backend
		rule.Protocol, rule.RemoteAddress, rule.Port = "TCP", "Any", "80-90"
		if err := validateBackend(&rule, backend); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []config.FirewallRule{
			{Backend: backend, Protocol: "Any", RemoteAddress: "Any", Port: "80"},
			{Backend: backend, Protocol: "TCP", RemoteAddress: "192.0.2.1,192.0.2.2", Port: "80"},
			{Backend: backend, Protocol: "UDP", RemoteAddress: "Any", Port: "80,90"},
		} {
			if validateBackend(&invalid, backend) == nil {
				t.Fatalf("%s accepted %+v", backend, invalid)
			}
		}
	}
	rule := testRule()
	rule.Port = strings.Repeat("80,", 16) + "81"
	if validateBackend(&rule, rule.Backend) == nil {
		t.Fatal("accepted more than 32 combinations")
	}
}

func TestManualIPBlock(t *testing.T) {
	rule := testRule()
	rule.Protocol = "IP"
	rule.Port = "*"
	rule.RemoteAddress = "192.0.2.0/24"
	if err := validateBackend(&rule, rule.Backend); err != nil {
		t.Fatal(err)
	}
	batch, err := nftBatch(change{Next: &rule}, "")
	if err != nil || !strings.Contains(batch, "ip saddr 192.0.2.0/24 drop") || strings.Contains(batch, "dport") {
		t.Fatal(batch, err)
	}
	m := &Manager{}
	for _, source := range []string{"Any", "0.0.0.0/0", "::/0", "127.0.0.1", "::1", "192.0.2.1/24"} {
		if _, err := m.validateInput(RuleInput{Protocol: "IP", Port: "*", Action: "Block", RemoteAddress: source}); err == nil {
			t.Fatal(source)
		}
	}
}

func TestIsolatedNFTLifecycle(t *testing.T) {
	if os.Getenv("MSP_TEST_NETNS") != "1" {
		t.Skip("requires disposable network namespace")
	}
	ctx := context.Background()
	rule := testRule()
	if err := replaceNFT(ctx, change{Next: &rule}); err != nil {
		t.Fatal(err)
	}
	rules, err := systemRules(ctx, "nftables")
	if err != nil || len(rules) != 8 {
		t.Fatal(rules, err)
	}
	if err := replaceNFT(ctx, change{Old: &rule}); err != nil {
		t.Fatal(err)
	}
	if rules, err = systemRules(ctx, "nftables"); err != nil || len(rules) != 0 {
		t.Fatal(rules, err)
	}
}
