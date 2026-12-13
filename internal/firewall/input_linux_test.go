package firewall

import (
	"strings"
	"testing"
)

func TestInputSnapshot(t *testing.T) {
	raw := `-P INPUT DROP
-A INPUT -m conntrack --ctstate ESTABLISHED -j ACCEPT
-A INPUT -s 192.0.2.0/24 -p tcp -m tcp --dport 8000:8010 -m comment --comment "web app" -j ACCEPT
-A INPUT -p udp -m udp --dport 3478 -j DROP
-A INPUT -p tcp --dport 443 -j CUSTOM
-A INPUT -p tcp -m tcp --dport 80 -m comment --comment MSP-aabbccddee12 -j ACCEPT
-A INPUT -p tcp -m tcp --dport 9000 -m comment --comment "MSP-disabled:ACCEPT:staging"
-A INPUT -i eth0 -p tcp --dport 22 -j ACCEPT`
	rows := inputSnapshot(raw, "IPv4")
	if len(rows) != 7 || !strings.HasSuffix(rows[1].EditID, "-2") || rows[1].LocalPort != "8000-8010" || rows[1].Remark != "web app" || rows[1].RemoteAddress != "192.0.2.0/24" || rows[2].Action != "Block" || rows[2].Protocol != "UDP" || !rows[4].Managed || rows[5].Enabled || rows[5].Remark != "staging" {
		t.Fatalf("unexpected rules: %+v", rows)
	}
	for _, i := range []int{0, 3, 4, 6} {
		if rows[i].EditID != "" {
			t.Fatalf("unexpected editable rule: %v", rows[i])
		}
	}
	if rows[2].EditID == inputSnapshot(raw+"\n-A INPUT -j DROP", "IPv4")[2].EditID || rows[2].EditID == inputSnapshot(raw, "IPv6")[2].EditID {
		t.Fatal("stale or cross-family edit accepted")
	}
	if rows[2].EditID != inputSnapshot(raw, "IPv4")[2].EditID {
		t.Fatal("unchanged snapshot must retain its edit ID")
	}
	if rows[2].EditID == inputSnapshot(strings.Replace(raw, "-P INPUT DROP", "-P INPUT ACCEPT", 1), "IPv4")[2].EditID {
		t.Fatal("policy change did not invalidate edit ID")
	}
}

func TestInputChange(t *testing.T) {
	r := &RuleInput{Protocol: "UDP", Port: "53", RemoteAddress: "2001:db8::/64", Action: "Allow", Remark: "DNS", Enabled: true}
	args, err := inputArgs(3, "IPv6", r)
	if err != nil || strings.Join(args, " ") != "-R INPUT 3 -s 2001:db8::/64 -p udp --dport 53 -m comment --comment DNS -j ACCEPT" {
		t.Fatal(args, err)
	}
	if _, err := inputArgs(3, "IPv4", r); err == nil {
		t.Fatal("mixed IP families")
	}
	r.Enabled = false
	args, err = inputArgs(3, "IPv6", r)
	if err != nil || args[len(args)-1] != "MSP-disabled:ACCEPT:DNS" {
		t.Fatal(args, err)
	}
	r.Port = "53,54"
	if _, err := inputArgs(3, "IPv6", r); err == nil {
		t.Fatal("ambiguous replacement")
	}
	args, err = inputArgs(3, "IPv6", nil)
	if err != nil || strings.Join(args, " ") != "-D INPUT 3" {
		t.Fatal(args, err)
	}
}
