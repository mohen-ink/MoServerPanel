package security

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

type mockFirewallBackend struct {
	mu        sync.Mutex
	syncCount int
	lastSpecs []FirewallRuleSpec
}

func (m *mockFirewallBackend) SyncRules(specs []FirewallRuleSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncCount++
	cp := make([]FirewallRuleSpec, len(specs))
	copy(cp, specs)
	m.lastSpecs = cp
	return nil
}

func (m *mockFirewallBackend) EnableProfiles(profiles []string) ([]string, error) {
	if len(profiles) == 0 {
		return []string{"Public"}, nil
	}
	return profiles, nil
}

func (m *mockFirewallBackend) Status() FirewallStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return FirewallStatus{
		ServiceRunning: true,
		ServiceStatus:  "running",
		PublicEnabled:  true,
		ActiveProfiles: []string{"Public"},
		ActiveEnabled:  true,
		RuleCount:      len(m.lastSpecs),
	}
}

type staticPortResolver struct {
	rdp   int
	ssh   int
	panel int
}

func (s staticPortResolver) RDPPort() int   { return s.rdp }
func (s staticPortResolver) SSHPort() int   { return s.ssh }
func (s staticPortResolver) PanelPort() int { return s.panel }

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
	if got := FormatWinFirewallAddr("198.51.100.0/24"); got != "198.51.100.0/255.255.255.0" {
		t.Errorf("FormatWinFirewallAddr CIDR = %q", got)
	}
	if got := FormatWinFirewallAddr("198.51.100.7"); got != "198.51.100.7/255.255.255.255" {
		t.Errorf("FormatWinFirewallAddr IP = %q", got)
	}
}

func TestEVTXParsing(t *testing.T) {
	xml4625 := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event">
		<System>
			<EventID>4625</EventID>
			<EventRecordID>9001</EventRecordID>
			<TimeCreated SystemTime="2026-12-06T08:15:30.1234567Z"/>
		</System>
		<EventData>
			<Data Name="TargetUserName">Administrator</Data>
			<Data Name="LogonType">3</Data>
			<Data Name="Status">0xc000006d</Data>
			<Data Name="SubStatus">0xc000006a</Data>
			<Data Name="IpAddress">::ffff:198.51.100.88</Data>
		</EventData>
	</Event>`

	ev, ok := ParseSecurity4625XML(xml4625)
	if !ok {
		t.Fatal("expected ParseSecurity4625XML to succeed")
	}
	if ev.IP != "198.51.100.88" || ev.Username != "Administrator" || ev.EventID != 4625 || ev.Source != "evtx:4625" {
		t.Fatalf("unexpected parsed 4625 event: %+v", ev)
	}

	// Interactive local logon (LogonType 2) must be ignored
	xmlLocal := `<Event><System><EventID>4625</EventID></System><EventData><Data Name="LogonType">2</Data><Data Name="IpAddress">198.51.100.88</Data></EventData></Event>`
	if _, ok := ParseSecurity4625XML(xmlLocal); ok {
		t.Fatal("expected LogonType=2 to be ignored")
	}

	xml140 := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event">
		<System>
			<EventID>140</EventID>
			<EventRecordID>102</EventRecordID>
			<TimeCreated SystemTime="2026-12-06T08:15:30.500Z"/>
		</System>
		<EventData>
			<Data Name="IPString">198.51.100.88:55123</Data>
		</EventData>
	</Event>`

	ev140, ok := ParseRdpCoreTS140XML(xml140)
	if !ok || ev140.IP != "198.51.100.88" || ev140.Source != "evtx:140" {
		t.Fatalf("unexpected parsed 140 event: ok=%v ev=%+v", ok, ev140)
	}

	xmlLSM21 := `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event">
		<System>
			<EventID>21</EventID>
			<EventRecordID>55</EventRecordID>
			<TimeCreated SystemTime="2026-12-06T08:20:00Z"/>
		</System>
		<UserData>
			<EventXML xmlns="Event_NS">
				<User>WIN-SRV\Administrator</User>
				<SessionID>2</SessionID>
				<Address>203.0.113.10</Address>
			</EventXML>
		</UserData>
	</Event>`

	evLSM, ok := ParseLocalSessionManagerXML(xmlLSM21)
	if !ok || !evLSM.Success || evLSM.IP != "203.0.113.10" || evLSM.Username != `WIN-SRV\Administrator` {
		t.Fatalf("unexpected parsed LSM 21 event: ok=%v ev=%+v", ok, evLSM)
	}
}

func TestFail2BanEngineLifecycleAndDedup(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fw := &mockFirewallBackend{}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	mgr := NewManager(store, fw, staticPortResolver{rdp: 3389, ssh: 2222, panel: 8900})
	mgr.nowFn = func() time.Time { return now }

	// 1. Private IP should be exempt by default
	for i := 0; i < 10; i++ {
		if banned, _ := mgr.RecordFailure("rdp", "192.168.1.50", "Administrator", "evtx:4625", "密码错误"); banned {
			t.Fatal("private IP should be exempt when IgnorePrivateIPs=true")
		}
	}

	// 2. Cross-source dedup: 4 pairs of (4625 + 140) within 1s must only count as 4 failures (threshold is 5!)
	attacker := "198.51.100.77"
	for i := 0; i < 4; i++ {
		ts := now.Add(time.Duration(i*5) * time.Second)
		mgr.handleRDPEvent(ParsedLoginEvent{
			EventID:   4625,
			Timestamp: ts,
			IP:        attacker,
			Username:  "Administrator",
			Detail:    "密码错误",
			Source:    "evtx:4625",
		})
		mgr.handleRDPEvent(ParsedLoginEvent{
			EventID:   140,
			Timestamp: ts.Add(400 * time.Millisecond),
			IP:        attacker,
			Detail:    "RdpCoreTS 140",
			Source:    "evtx:140",
		})
	}
	if banned, _ := mgr.IsBanned("rdp", attacker); banned {
		t.Fatal("4 deduplicated attempts must not trigger maxRetry=5 ban")
	}

	// 5th attempt triggers ban
	mgr.handleRDPEvent(ParsedLoginEvent{
		EventID:   4625,
		Timestamp: now.Add(25 * time.Second),
		IP:        attacker,
		Username:  "Administrator",
		Detail:    "密码错误",
		Source:    "evtx:4625",
	})
	if banned, rem := mgr.IsBanned("rdp", attacker); !banned || rem != 0 {
		t.Fatalf("expected attacker %s to be permanently banned on 5th attempt, banned=%v rem=%v", attacker, banned, rem)
	}
	// Since default blockScope is "all", attacker is also blocked on panel and ssh
	if banned, _ := mgr.IsBanned("panel", attacker); !banned {
		t.Fatal("expected full-port ban to also block panel namespace")
	}

	// 3. Firewall spec generation
	if err := mgr.SyncFirewallNow(); err != nil {
		t.Fatalf("SyncFirewallNow: %v", err)
	}
	if len(fw.lastSpecs) != 1 || fw.lastSpecs[0].Protocol != "Any" || len(fw.lastSpecs[0].RemoteAddresses) != 1 {
		t.Fatalf("unexpected firewall specs: %+v", fw.lastSpecs)
	}

	// 4. Adding to whitelist automatically unbans & resyncs firewall
	entry, unbanned, err := mgr.AddWhitelist("198.51.100.0/24", "Office CIDR")
	if err != nil {
		t.Fatalf("AddWhitelist: %v", err)
	}
	if entry.Target != "198.51.100.0/24" || unbanned != 1 {
		t.Fatalf("unexpected whitelist result: entry=%+v unbanned=%d", entry, unbanned)
	}
	if banned, _ := mgr.IsBanned("rdp", attacker); banned {
		t.Fatal("expected whitelisted IP to be unbanned")
	}
	if len(fw.lastSpecs) != 0 {
		t.Fatalf("expected firewall specs to be cleared after unban, got %+v", fw.lastSpecs)
	}

	// 5. Manual ban refused if overlapping whitelist
	if _, err := mgr.ManualBan(ManualBanInput{Target: attacker, DurationSeconds: 0}); err == nil {
		t.Fatal("expected manual ban of whitelisted IP to fail")
	}

	// 6. Manual ban on another IP + expiration pruning
	ban, err := mgr.ManualBan(ManualBanInput{
		Target:          "203.0.113.99",
		DurationSeconds: 60,
		BlockScope:      "port",
		TargetPort:      3389,
		Reason:          "测试手动封禁",
	})
	if err != nil {
		t.Fatalf("ManualBan: %v", err)
	}
	// Port-scoped RDP ban generates both TCP and UDP rules
	if len(fw.lastSpecs) != 2 {
		t.Fatalf("expected 2 firewall specs (TCP+UDP 3389), got %+v", fw.lastSpecs)
	}

	// Advance time past expiration -> PruneExpired removes it
	now = now.Add(2 * time.Minute)
	if removed := mgr.PruneExpired(true); removed != 1 {
		t.Fatalf("expected 1 expired ban pruned, got %d (ban=%+v)", removed, ban)
	}
	if banned, _ := mgr.IsBanned("rdp", "203.0.113.99"); banned {
		t.Fatal("expected expired ban to no longer be active")
	}
}

func TestBuildFirewallSpecsChunkingAndDedup(t *testing.T) {
	bans := make([]config.SecurityBan, 0, 450)
	for i := 0; i < 450; i++ {
		bans = append(bans, config.SecurityBan{
			Target:     fmt.Sprintf("198.51.%d.%d", i/250, (i%250)+1),
			Namespace:  "rdp",
			BlockScope: "all",
			FirewallOn: true,
			Permanent:  true,
		})
	}
	// Duplicate IP in port scope should be deduplicated because it's already in "all"
	bans = append(bans, config.SecurityBan{
		Target:     "198.51.0.1",
		Namespace:  "rdp",
		BlockScope: "port",
		TargetPort: 3389,
		FirewallOn: true,
		Permanent:  true,
	})
	// Unique IP only in SSH port scope
	bans = append(bans, config.SecurityBan{
		Target:     "203.0.113.5",
		Namespace:  "ssh",
		BlockScope: "port",
		TargetPort: 2222,
		FirewallOn: true,
		Permanent:  true,
	})

	specs := BuildFirewallSpecs(bans, 3389)
	// 450 IPs chunked by 200 = 3 "All" rules + 1 TCP/2222 rule = 4 rules total
	if len(specs) != 4 {
		t.Fatalf("expected 4 chunked rules, got %d: %+v", len(specs), specs)
	}
	if len(specs[0].RemoteAddresses) != 200 || len(specs[1].RemoteAddresses) != 200 || len(specs[2].RemoteAddresses) != 50 {
		t.Fatalf("unexpected chunk sizes: %d, %d, %d",
			len(specs[0].RemoteAddresses), len(specs[1].RemoteAddresses), len(specs[2].RemoteAddresses))
	}
	if specs[3].Protocol != "TCP" || specs[3].LocalPort != "2222" {
		t.Fatalf("unexpected 4th rule: %+v", specs[3])
	}
}

func TestCOMFirewallStatusReadOnly(t *testing.T) {
	fw := platformFirewall()
	st := fw.Status()
	t.Logf("COM Firewall status: svc=%s running=%v domain=%v private=%v public=%v active=%v activeOn=%v rules=%d",
		st.ServiceStatus, st.ServiceRunning, st.DomainEnabled, st.PrivateEnabled, st.PublicEnabled,
		st.ActiveProfiles, st.ActiveEnabled, st.RuleCount)
	if st.ServiceStatus == "" {
		t.Fatal("expected non-empty ServiceStatus")
	}
}
