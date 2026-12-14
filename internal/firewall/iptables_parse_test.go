package firewall

import (
	"strings"
	"testing"
)

func TestInputSubchainsAndEditing(t *testing.T) {
	inputRaw := `-P INPUT ACCEPT
-A INPUT -j 1PANEL_BASIC_BEFORE
-A INPUT -j 1PANEL_BASIC
-A INPUT -j 1PANEL_BASIC_AFTER
-A INPUT -p tcp -j f2b-sshd
-A INPUT -j DOCKER-USER`

	chains := extractInputSubchains(inputRaw)
	if strings.Join(chains, ",") != "1PANEL_BASIC_BEFORE,1PANEL_BASIC,1PANEL_BASIC_AFTER" {
		t.Fatalf("unexpected subchains: %v", chains)
	}

	subRaw := `-N 1PANEL_BASIC
-A 1PANEL_BASIC -p tcp -m tcp --dport 7500 -j ACCEPT
-A 1PANEL_BASIC -s 172.18.0.10/32 -p tcp -m tcp --dport 10809 -j ACCEPT
-A 1PANEL_BASIC -p tcp -m tcp --dport 24434:24440 -j ACCEPT`

	rows := chainSnapshot(subRaw, "IPv4", "1PANEL_BASIC")
	if len(rows) != 3 {
		t.Fatalf("expected 3 subchain rules, got %d", len(rows))
	}
	if rows[0].Group != "1PANEL_BASIC" || rows[0].LocalPort != "7500" || rows[0].Action != "Allow" {
		t.Fatalf("unexpected row[0]: %+v", rows[0])
	}
	if rows[1].RemoteAddress != "172.18.0.10/32" || rows[2].LocalPort != "24434-24440" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	fam, ch, ok := parseEditIDTarget(rows[0].EditID)
	if !ok || fam != "IPv4" || ch != "1PANEL_BASIC" {
		t.Fatalf("unexpected edit id target: %q -> (%q, %q, %v)", rows[0].EditID, fam, ch, ok)
	}
	args, err := chainRuleArgs(ch, 1, fam, &RuleInput{
		Protocol: "TCP", Port: "7500", RemoteAddress: "Any", Action: "Allow", Enabled: true, Remark: "MoFRP",
	})
	if err != nil || strings.Join(args, " ") != "-R 1PANEL_BASIC 1 -p tcp --dport 7500 -m comment --comment MoFRP -j ACCEPT" {
		t.Fatalf("unexpected chainRuleArgs: %v %v", args, err)
	}
}

func TestIPTablesAllowInsertIndex(t *testing.T) {
	// Standard INPUT with f2b before rules and catch-all DROP at the end
	withDrop := `-P INPUT ACCEPT
-A INPUT -i lo -j ACCEPT
-A INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
-A INPUT -p tcp -j f2b-sshd
-A INPUT -p tcp --dport 22 -j ACCEPT
-A INPUT -p tcp -j DROP
-A INPUT -p udp -j DROP`
	if got := iptablesAllowInsertIndex(withDrop); got != 5 {
		t.Fatalf("expected insert index 5 (before catch-all tcp DROP), got %d", got)
	}

	// Legacy 1Panel chains in INPUT
	with1Panel := `-P INPUT ACCEPT
-A INPUT -j 1PANEL_BASIC_BEFORE
-A INPUT -j 1PANEL_BASIC
-A INPUT -j 1PANEL_BASIC_AFTER
-A INPUT -p tcp -j f2b-sshd`
	if got := iptablesAllowInsertIndex(with1Panel); got != 3 {
		t.Fatalf("expected insert index 3 (before 1PANEL_BASIC_AFTER), got %d", got)
	}

	// No catch-all DROP -> append (0)
	openInput := `-P INPUT ACCEPT
-A INPUT -p tcp -j f2b-sshd
-A INPUT -p tcp --dport 80 -j ACCEPT
-A INPUT -s 1.2.3.4/32 -j DROP`
	if got := iptablesAllowInsertIndex(openInput); got != 0 {
		t.Fatalf("expected append (0) when no catch-all DROP exists, got %d", got)
	}
}
