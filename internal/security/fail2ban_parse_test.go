package security

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFail2BanJailNames(t *testing.T) {
	names := parseJails("Status\n`- Jail list:\tmo-server-panel, sshd, web.1, --all, x/y, bad name, " + strings.Repeat("a", 101))
	if !slices.Equal(names, []string{"mo-server-panel", "sshd", "web.1"}) {
		t.Fatal(names)
	}
	for _, tc := range []struct {
		names       []string
		input, want string
	}{
		{names, "", "sshd"},
		{names[:1], "", "mo-server-panel"},
		{names, "web.1", "web.1"},
		{names, "unknown", ""},
		{nil, "", ""},
	} {
		got, err := banJail(tc.names, tc.input)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("banJail(%v, %q) = %q, %v", tc.names, tc.input, got, err)
		}
	}
}

func TestParseJailStatus(t *testing.T) {
	output := "Status for the jail: sshd\n|- Filter\n|  |- Currently failed:\t112\n|  |- Total failed:\t528\n" +
		"|  `- Journal matches:\t_SYSTEMD_UNIT=sshd.service + _COMM=sshd\n`- Actions\n" +
		"   |- Currently banned:\t6\n   |- Total banned:\t18\n" +
		"   `- Banned IP list:\t2001:db8::2 192.0.2.10 ::ffff:192.0.2.10 bad fe80::1%eth0\n"
	j := parseJailStatus("sshd", output)
	if j.Name != "sshd" || j.CurrentlyFailed != 112 || j.TotalFailed != 528 || j.CurrentlyBanned != 6 || j.TotalBanned != 18 ||
		!slices.Equal(j.BannedIPs, []string{"192.0.2.10", "2001:db8::2"}) {
		t.Fatalf("status = %+v", j)
	}
	empty := parseJailStatus("sshd", "`- Banned IP list:\t")
	data, err := json.Marshal(empty)
	if err != nil || !strings.Contains(string(data), `"bannedIps":[]`) || !strings.Contains(string(data), `"bans":[]`) {
		t.Fatalf("empty status = %s, %v", data, err)
	}
}

func TestParseBanRecords(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	ips := []string{"192.0.2.10", "124.158.5.154", "2001:db8::2", "192.0.2.13", "192.0.2.11"}
	output := `124.158.5.154 	2026-12-13 17:31:11 + -1 = 9999-12-31 23:59:59
::ffff:192.0.2.10 	2026-12-14 08:00:00 + 3600 = 2026-12-14 09:00:00
2001:db8::2 2026-12-14 08:00:00 + 0 = 2026-12-14 08:00:00
192.0.2.13 2026-12-14 10:00:00 + 10 = 9999-12-31 23:59:59
192.0.2.11 2026-12-33 10:00:00 + 60 = 2026-12-14 10:01:00
192.0.2.12 2026-12-14 10:00:00 + 60 = 2026-12-14 10:01:00
invalid line`
	want := []Fail2BanBanRecord{
		{IP: "192.0.2.13", BannedAt: "2026-12-14T10:00:00+08:00", Permanent: true},
		{IP: "192.0.2.10", BannedAt: "2026-12-14T08:00:00+08:00", ExpiresAt: "2026-12-14T09:00:00+08:00"},
		{IP: "2001:db8::2", BannedAt: "2026-12-14T08:00:00+08:00", Permanent: true},
		{IP: "124.158.5.154", BannedAt: "2026-12-13T17:31:11+08:00", Permanent: true},
		{IP: "192.0.2.11"},
	}
	if got := parseBanRecords(ips, output, loc, false); !slices.Equal(got, want) {
		t.Fatalf("bans = %+v", got)
	}
	fallback := parseBanRecords(ips[:2], "", loc, true)
	if !slices.Equal(fallback, []Fail2BanBanRecord{{IP: ips[1], Permanent: true}, {IP: ips[0], Permanent: true}}) || parseBanRecords(nil, "", loc, false) == nil {
		t.Fatalf("fallback = %+v", fallback)
	}
}

func TestUpdateIgnore(t *testing.T) {
	const original = "192.0.2.11/24, 192.0.2.0/24  ::ffff:203.0.113.8,203.0.113.8"
	for _, tc := range []struct {
		target string
		add    bool
		want   string
	}{
		{"203.0.113.8", true, "192.0.2.0/24 203.0.113.8"},
		{"2001:db8::1", true, "192.0.2.0/24 203.0.113.8 2001:db8::1"},
		{"192.0.2.0/24", false, "203.0.113.8"},
		{"203.0.113.8", false, "192.0.2.0/24"},
	} {
		if got, err := updateIgnore(original, tc.target, tc.add); err != nil || got != tc.want {
			t.Errorf("update %q, add=%t: %q, %v", tc.target, tc.add, got, err)
		}
	}
	if _, err := updateIgnore("192.0.2.1,bad", "", false); err == nil {
		t.Fatal("accepted invalid whitelist")
	}
}

func TestParseJournalEvent(t *testing.T) {
	const prefix = "2026-12-14T15:18:22+0800 VM-0-6-debian "
	for _, tc := range []struct{ line, ns, action, ip, user string }{
		{"sshd[763485]: Failed password for invalid user user from 103.234.19.205 port 52315 ssh2", "ssh", "auth_fail", "103.234.19.205", "user"},
		{"sshd[766905]: Failed password for root from 122.163.127.144 port 62169 ssh2", "ssh", "auth_fail", "122.163.127.144", "root"},
		{"sshd[768850]: Invalid user admin from 14.46.58.104 port 48834", "ssh", "auth_fail", "14.46.58.104", "admin"},
		{"sshd[768850]: Failed publickey for root from 2001:db8::1 port 48834 ssh2", "ssh", "auth_fail", "2001:db8::1", "root"},
		{"sshd[768850]: maximum authentication attempts exceeded for invalid user test from 14.46.58.104 port 48834 ssh2", "ssh", "auth_fail", "14.46.58.104", "test"},
		{"mo-server-panel[759484]: 2026/12/14 15:20:01 [auth] panel login failure remote_ip=::ffff:203.0.113.5", "panel", "auth_fail", "203.0.113.5", ""},
		{"fail2ban-server[1234]: fail2ban.actions [1234]: NOTICE [sshd] Ban 101.32.241.122", "ssh", "ban", "101.32.241.122", ""},
		{"fail2ban-server[1234]: fail2ban.actions [1234]: NOTICE [sshd] Unban 101.32.241.122", "ssh", "unban", "101.32.241.122", ""},
		{"fail2ban[1]: [mo-server-panel] Ban 192.0.2.2", "panel", "ban", "192.0.2.2", ""},
		{"fail2ban[1]: [web-auth] Ban 192.0.2.3", "web-auth", "ban", "192.0.2.3", ""},
	} {
		ev, ok := parseJournalEvent(prefix + tc.line)
		if !ok || ev.Namespace != tc.ns || ev.Action != tc.action || ev.Username != tc.user || ev.IP != tc.ip || ev.Timestamp.Format(time.RFC3339) != "2026-12-14T15:18:22+08:00" || ev.Detail == "" || ev.Source == "" {
			t.Errorf("%s: %+v", tc.line, ev)
		}
	}
	for _, line := range []string{
		prefix + "fail2ban-server[1]: [sshd] Restore Ban 192.0.2.1",
		prefix + "sshd[2]: Failed password for guest from bad port 1",
		prefix + "sshd[2]: Accepted password for admin from 192.0.2.2",
		prefix + "other: [sshd] Ban 192.0.2.1",
		"invalid-date host sshd: Invalid user admin from 192.0.2.1",
		"not a journal line",
	} {
		if _, ok := parseJournalEvent(line); ok {
			t.Errorf("unexpected event: %s", line)
		}
	}
}

func TestParseFail2BanLogEvent(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	const prefix = "2026-12-13 17:31:12,313 fail2ban.actions        [345875]: NOTICE  "
	for _, tc := range []struct{ detail, ns, action, ip string }{
		{"[sshd] Ban 124.158.5.154", "ssh", "ban", "124.158.5.154"},
		{"[mo-server-panel] Unban ::ffff:101.32.241.122", "panel", "unban", "101.32.241.122"},
		{"[web-auth] Ban 2001:db8::1", "web-auth", "ban", "2001:db8::1"},
	} {
		ev, ok := parseFail2BanLogEvent(prefix+tc.detail, loc)
		if !ok || ev.Timestamp.Format(time.RFC3339Nano) != "2026-12-13T17:31:12.313+08:00" ||
			ev.Source != "fail2ban" || ev.Namespace != tc.ns || ev.Action != tc.action || ev.IP != tc.ip {
			t.Errorf("%s: %+v", tc.detail, ev)
		}
	}
	for _, line := range []string{
		prefix + "[sshd] Restore Ban 124.158.5.154",
		prefix + "[sshd] Ban invalid",
		"bad timestamp fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.1",
		"actions [1]: NOTICE [sshd] Ban 192.0.2.1",
	} {
		if _, ok := parseFail2BanLogEvent(line, loc); ok {
			t.Errorf("unexpected event: %s", line)
		}
	}
}

func TestLinuxEventLogMerge(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.FixedZone("CST", 8*3600))
	const file = `2026-12-13 11:59:59,999 fail2ban.actions [345875]: NOTICE [sshd] Ban 192.0.2.1
2026-12-14 03:30:25,234 fail2ban.actions        [345875]: NOTICE  [sshd] Ban 43.156.235.179
2026-12-14 11:30:42,225 fail2ban.actions        [345875]: NOTICE  [sshd] Unban 101.32.241.122`
	const journal = `2026-12-13T19:30:25Z host fail2ban-server[1]: NOTICE [sshd] Ban 43.156.235.179
2026-12-14T11:30:42+0800 host fail2ban-server[1]: NOTICE [sshd] Unban 101.32.241.122
2026-12-14T03:30:25+0800 host fail2ban-server[1]: NOTICE [sshd] Unban 43.156.235.179
2026-12-14T03:30:25+0800 host fail2ban-server[1]: NOTICE [mo-server-panel] Ban 43.156.235.179
2026-12-14T03:30:25+0800 host fail2ban-server[1]: NOTICE [sshd] Ban 192.0.2.2`
	for _, tc := range []struct {
		journal     string
		total, bans int
	}{{"", 2, 1}, {journal, 5, 3}} {
		got := parseLinuxSecurityEvents(tc.journal, file, now, 250, nil, 0)
		if got.Total != tc.total || len(got.Items) != tc.total || got.Stats.TodayBans != tc.bans ||
			got.Items[0].Action != "unban" || got.Items[1].Action != "ban" || got.Items[1].Timestamp.Nanosecond() != 234000000 {
			t.Fatalf("merged events = %+v", got)
		}
	}
}

func TestLinuxEventStats(t *testing.T) {
	now := time.Date(2026, 12, 14, 1, 30, 0, 0, time.FixedZone("CST", 8*3600))
	log := `2026-12-14T01:15:00+0800 host sshd[5]: Invalid user root from 192.0.2.1
2026-12-14T01:15:00+0800 host sshd[5]: Failed password for invalid user root from 192.0.2.1
2026-12-13T16:00:00Z host fail2ban-server[1]: [sshd] Ban 192.0.2.1
2026-12-14T00:10:00+08:00 host mo-server-panel[1]: [auth] panel login failure remote_ip=192.0.2.2
2026-12-13T23:59:59+0800 host fail2ban-server[1]: [sshd] Ban 192.0.2.2
2026-12-13T23:59:59+0800 host sshd[1]: Failed publickey for root from 192.0.2.1
2026-12-13T02:00:00+0800 host sshd[1]: Failed password for admin from 192.0.2.1
2026-12-13T01:30:00+0800 host sshd[1]: Failed password for admin from 192.0.2.2
2026-12-13T01:29:59+0800 host sshd[1]: Invalid user old from 192.0.2.1
2026-12-14T01:31:00+0800 host sshd[1]: Invalid user future from 192.0.2.1
2026-12-14T01:22:00+0800 host fail2ban-server[1]: [sshd] Unban 192.0.2.2`
	result := parseLinuxSecurityEvents(log, "", now, 2, map[string]bool{"192.0.2.1": true}, 90)
	if result.Total != 8 || len(result.Items) != 2 || result.Items[0].Action != "unban" || result.Items[0].ID == "" || !strings.HasPrefix(result.Items[1].Detail, "Failed password") {
		t.Fatalf("results = %+v", result)
	}
	s := result.Stats
	if s.TodayFailures != 2 || s.TodayBans != 1 || s.TotalFailures != 90 || s.ActiveBans != 1 {
		t.Fatalf("stats = %+v", s)
	}
	if !slices.Equal(s.TopIPs, []linuxRankItem{{"192.0.2.1", 3, true}, {"192.0.2.2", 2, false}}) ||
		!slices.Equal(s.TopUsernames, []linuxRankItem{{"admin", 2, false}, {"root", 2, false}}) {
		t.Fatalf("rankings = %+v, %+v", s.TopIPs, s.TopUsernames)
	}
	if len(s.HourlyTrend) != 24 {
		t.Fatal(s.HourlyTrend)
	}
	for i, point := range s.HourlyTrend {
		count := 0
		if i == 0 || i >= 21 {
			count = 1
		}
		if point.Hour != fmt.Sprintf("%02d:00", (i+2)%24) || point.Count != count {
			t.Errorf("bucket %d = %+v", i, point)
		}
	}
}

func TestLinuxEventLimitsAndRanking(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var log strings.Builder
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&log, "%s host sshd[1]: Failed password for user%d from 192.0.2.%d\n", now.Add(-time.Duration(i)*time.Second).Format(time.RFC3339), i%10, i%10)
	}
	for limit, want := range map[int]int{-1: 250, 0: 250, 20: 20, 501: 500} {
		result := parseLinuxSecurityEvents(log.String(), "", now, limit, nil, 5)
		s := result.Stats
		if len(result.Items) != want || result.Total != 600 || s.TotalFailures != 600 || s.TodayFailures != 600 ||
			len(s.TopIPs) != 8 || len(s.TopUsernames) != 8 || s.TopIPs[7].Key != "192.0.2.7" || s.TopUsernames[0].Count != 60 {
			t.Fatalf("limit %d: %d items, %+v", limit, len(result.Items), s)
		}
	}
	empty := parseLinuxSecurityEvents("", "", now, 0, nil, 0)
	if empty.Items == nil || empty.Total != 0 || empty.Stats.TopIPs == nil || empty.Stats.TopUsernames == nil || len(empty.Stats.HourlyTrend) != 24 {
		t.Fatalf("empty result = %+v", empty)
	}
}

func TestFail2BanSummaryAndPagination(t *testing.T) {
	status := Fail2BanStatus{
		Installed: true,
		Active:    true,
		Jails:     []string{"sshd"},
		JailItems: []JailStatus{
			{
				Name:            "sshd",
				CurrentlyBanned: 3,
				TotalBanned:     10,
				BannedIPs:       []string{"1.1.1.1", "2.2.2.2", "3.3.3.3"},
				Bans: []Fail2BanBanRecord{
					{IP: "1.1.1.1", Permanent: true},
					{IP: "2.2.2.2", Permanent: false, ExpiresAt: "2026-12-15T00:00:00Z"},
					{IP: "3.3.3.3", Permanent: true},
				},
			},
		},
	}

	summary := Fail2BanStatusSummary(status)
	if len(summary.JailItems) != 1 || summary.JailItems[0].PermanentBanned != 2 || len(summary.JailItems[0].Bans) != 0 || len(summary.JailItems[0].BannedIPs) != 0 {
		t.Fatalf("unexpected summary: %+v", summary.JailItems)
	}

	panelBans := []BanListItem{
		{ID: "p1", Target: "4.4.4.4", IP: "4.4.4.4", Username: "admin", Permanent: true, BannedAt: time.Now()},
	}

	p1 := FilterAndPaginateFail2BanBans(status, panelBans, 1, 2, "", "")
	if p1.Total != 4 || p1.TotalBans != 4 || p1.PermanentBans != 3 || len(p1.Items) != 2 || p1.Items[0].IP != "1.1.1.1" {
		t.Fatalf("unexpected page 1: %+v", p1)
	}

	p2 := FilterAndPaginateFail2BanBans(status, panelBans, 2, 2, "", "")
	if len(p2.Items) != 2 || p2.Items[1].IP != "4.4.4.4" || p2.Items[1].Source != "panel" {
		t.Fatalf("unexpected page 2: %+v", p2)
	}

	filtered := FilterAndPaginateFail2BanBans(status, panelBans, 1, 20, "admin", "panel")
	if filtered.Total != 1 || filtered.TotalBans != 4 || filtered.Items[0].IP != "4.4.4.4" {
		t.Fatalf("unexpected filtered page: %+v", filtered)
	}
}
