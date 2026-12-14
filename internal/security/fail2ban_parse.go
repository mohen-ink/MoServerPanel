package security

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

const panelJail = "mo-server-panel"

type JailPolicy struct {
	SSH     bool   `json:"ssh,omitempty"`
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Find    int    `json:"find"`
	Retry   int    `json:"retry"`
	Ban     int    `json:"ban"` // 0 means permanent in the panel.
	Ignore  string `json:"ignore"`
}

type Fail2BanBanRecord struct {
	IP        string `json:"ip"`
	BannedAt  string `json:"bannedAt,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	Permanent bool   `json:"permanent"`
}

type JailStatus struct {
	Name            string              `json:"name"`
	CurrentlyFailed int                 `json:"currentlyFailed"`
	TotalFailed     int                 `json:"totalFailed"`
	CurrentlyBanned int                 `json:"currentlyBanned"`
	TotalBanned     int                 `json:"totalBanned"`
	PermanentBanned int                 `json:"permanentBanned,omitempty"`
	BannedIPs       []string            `json:"bannedIps"`
	Bans            []Fail2BanBanRecord `json:"bans"`
}

type Fail2BanBanPageItem struct {
	ID         string `json:"id,omitempty"`
	IP         string `json:"ip"`
	Source     string `json:"source"`
	FirewallOn bool   `json:"firewallOn"`
	Username   string `json:"username,omitempty"`
	BannedAt   string `json:"bannedAt,omitempty"`
	ExpiresAt  string `json:"expiresAt,omitempty"`
	Permanent  bool   `json:"permanent"`
}

type PaginatedFail2BanBans struct {
	Items         []Fail2BanBanPageItem `json:"items"`
	Total         int                   `json:"total"`
	Page          int                   `json:"page"`
	PageSize      int                   `json:"pageSize"`
	TotalBans     int                   `json:"totalBans"`
	PermanentBans int                   `json:"permanentBans"`
}

type Fail2BanStatus struct {
	Installed bool         `json:"installed"`
	Active    bool         `json:"active"`
	Managed   bool         `json:"managed"`
	Jails     []string     `json:"jails"`
	JailItems []JailStatus `json:"jailItems"`
	Policy    JailPolicy   `json:"policy"`
	SSHPolicy JailPolicy   `json:"sshPolicy"`
	ClientIP  string       `json:"clientIp,omitempty"`
	Error     string       `json:"error,omitempty"`
}

var jailName = regexp.MustCompile(`^[[:alnum:]_][[:alnum:]_.-]{0,99}$`)

func parseJails(output string) []string {
	names := []string{}
	for line := range strings.SplitSeq(output, "\n") {
		if _, list, found := strings.Cut(line, "Jail list:"); found {
			for value := range strings.SplitSeq(list, ",") {
				name := strings.TrimSpace(value)
				if jailName.MatchString(name) {
					names = append(names, name)
				}
			}
		}
	}
	return names
}

func banJail(jails []string, name string) (string, error) {
	if len(jails) == 0 {
		return "", errors.New("请先启用至少一个防护规则")
	}
	if name == "" {
		if slices.Contains(jails, "sshd") {
			return "sshd", nil
		}
		return jails[0], nil
	}
	if !slices.Contains(jails, name) {
		return "", errors.New("防护规则不存在")
	}
	return name, nil
}

func parseJailStatus(name, output string) JailStatus {
	j := JailStatus{Name: name, BannedIPs: []string{}, Bans: []Fail2BanBanRecord{}}
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimLeft(key, " \t|-`") {
		case "Currently failed":
			j.CurrentlyFailed, _ = strconv.Atoi(value)
		case "Total failed":
			j.TotalFailed, _ = strconv.Atoi(value)
		case "Currently banned":
			j.CurrentlyBanned, _ = strconv.Atoi(value)
		case "Total banned":
			j.TotalBanned, _ = strconv.Atoi(value)
		case "Banned IP list":
			for raw := range strings.FieldsSeq(value) {
				if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" {
					j.BannedIPs = append(j.BannedIPs, ip.Unmap().String())
				}
			}
		}
	}
	slices.Sort(j.BannedIPs)
	j.BannedIPs = slices.Compact(j.BannedIPs)
	j.CurrentlyBanned = max(j.CurrentlyBanned, len(j.BannedIPs))
	return j
}

// Keep status as the IP snapshot even when --with-time is unsupported or incomplete.
func parseBanRecords(ips []string, output string, loc *time.Location, permanent bool) []Fail2BanBanRecord {
	const layout = "2006-01-02 15:04:05"
	timed := make(map[string]Fail2BanBanRecord)
	for line := range strings.SplitSeq(output, "\n") {
		f := strings.Fields(line)
		if len(f) != 8 || f[3] != "+" || f[5] != "=" {
			continue
		}
		ip, err := netip.ParseAddr(f[0])
		if err != nil || ip.Zone() != "" {
			continue
		}
		start, startErr := time.ParseInLocation(layout, f[1]+" "+f[2], loc)
		seconds, durationErr := strconv.Atoi(f[4])
		end, endErr := time.ParseInLocation(layout, f[6]+" "+f[7], loc)
		if startErr != nil || durationErr != nil || endErr != nil {
			continue
		}
		b := Fail2BanBanRecord{IP: ip.Unmap().String(), BannedAt: start.Format(time.RFC3339), Permanent: seconds <= 0 || end.Year() >= 9999}
		if !b.Permanent {
			b.ExpiresAt = end.Format(time.RFC3339)
		}
		timed[b.IP] = b
	}
	bans := make([]Fail2BanBanRecord, 0, len(ips))
	for _, ip := range ips {
		b, ok := timed[ip]
		if !ok {
			b = Fail2BanBanRecord{IP: ip, Permanent: permanent}
		}
		bans = append(bans, b)
	}
	sort.Slice(bans, func(i, k int) bool {
		if bans[i].BannedAt != bans[k].BannedAt {
			return bans[i].BannedAt > bans[k].BannedAt
		}
		return bans[i].IP < bans[k].IP
	})
	return bans
}

func updateIgnore(ignore, target string, add bool) (string, error) {
	var ips []string
	for raw := range strings.FieldsSeq(strings.ReplaceAll(ignore, ",", " ")) {
		value, _, err := NormalizeTarget(raw)
		if err != nil {
			return "", err
		}
		if value == "127.0.0.0/8" || value == "::1" {
			continue // Always present in the rendered jail.
		}
		if (add || value != target) && !slices.Contains(ips, value) {
			ips = append(ips, value)
		}
	}
	if add && !slices.Contains(ips, target) {
		ips = append(ips, target)
	}
	return strings.Join(ips, " "), nil
}

// The Windows statistics types live in policy_windows.go. Keep the same wire format.
type linuxRankItem struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Banned bool   `json:"banned,omitempty"`
}

type linuxTrendPoint struct {
	Hour  string `json:"hour"`
	Count int    `json:"count"`
}

type LinuxSecurityStats struct {
	ActiveBans    int               `json:"activeBans"`
	PermanentBans int               `json:"permanentBans"`
	TodayFailures int               `json:"todayFailures"`
	TodayBans     int               `json:"todayBans"`
	TotalFailures int               `json:"totalFailures"`
	TopIPs        []linuxRankItem   `json:"topIps"`
	TopUsernames  []linuxRankItem   `json:"topUsernames"`
	HourlyTrend   []linuxTrendPoint `json:"hourlyTrend"`
}

type LinuxSecurityEventsResponse struct {
	Items []config.SecurityEvent `json:"items"`
	Total int                    `json:"total"`
	Stats LinuxSecurityStats     `json:"stats"`
}

var (
	journalLine     = regexp.MustCompile(`^(\S+)\s+\S+\s+([\w.-]+)(?:\[\d+\])?:\s+(.+)$`)
	fail2banLogLine = regexp.MustCompile(`^(\S+ \S+)\s+fail2ban\.actions\s+\[\d+\]:\s+\w+\s+(.+)$`)
	sshFailure      = regexp.MustCompile(`^(?:(?:Failed (?:password|publickey)|maximum authentication attempts exceeded) for (?:invalid user )?|Invalid user )(\S+) from (\S+)`)
	jailAction      = regexp.MustCompile(`\[([\w.-]+)\]\s+(Ban|Unban)\s+(\S+)`)
)

func parseJournalEvent(line string) (config.SecurityEvent, bool) {
	var ev config.SecurityEvent
	fields := journalLine.FindStringSubmatch(line)
	if fields == nil {
		return ev, false
	}
	ts, err := time.Parse("2006-01-02T15:04:05-0700", fields[1])
	if err != nil {
		ts, err = time.Parse(time.RFC3339, fields[1])
		if err != nil {
			return ev, false
		}
	}
	return parseLinuxEvent(ts, fields[2], fields[3])
}

func parseFail2BanLogEvent(line string, loc *time.Location) (config.SecurityEvent, bool) {
	fields := fail2banLogLine.FindStringSubmatch(line)
	if fields == nil {
		return config.SecurityEvent{}, false
	}
	ts, err := time.ParseInLocation("2006-01-02 15:04:05,000", fields[1], loc)
	if err != nil {
		return config.SecurityEvent{}, false
	}
	return parseLinuxEvent(ts, "fail2ban", fields[2])
}

func parseLinuxEvent(ts time.Time, source, detail string) (config.SecurityEvent, bool) {
	ev := config.SecurityEvent{Timestamp: ts, Source: source, Detail: detail}
	var raw string
	switch ev.Source {
	case "sshd", "sshd-session":
		match := sshFailure.FindStringSubmatch(ev.Detail)
		if match == nil {
			return ev, false
		}
		ev.Namespace, ev.Action, ev.Username, raw = "ssh", "auth_fail", match[1], match[2]
	case panelJail:
		_, ip, ok := strings.Cut(ev.Detail, "[auth] panel login failure remote_ip=")
		if !ok {
			return ev, false
		}
		ev.Namespace, ev.Action, raw = "panel", "auth_fail", strings.TrimSpace(ip)
	case "fail2ban-server", "fail2ban":
		match := jailAction.FindStringSubmatch(ev.Detail)
		if match == nil || !jailName.MatchString(match[1]) {
			return ev, false
		}
		ev.Namespace, ev.Action, raw = match[1], strings.ToLower(match[2]), match[3]
		switch ev.Namespace {
		case "sshd":
			ev.Namespace = "ssh"
		case panelJail:
			ev.Namespace = "panel"
		}
	default:
		return ev, false
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil || ip.Zone() != "" {
		return ev, false
	}
	ev.IP = ip.Unmap().String()
	return ev, true
}

func linuxTopRank(counts map[string]int, banned map[string]bool) []linuxRankItem {
	items := make([]linuxRankItem, 0, len(counts))
	for key, count := range counts {
		items = append(items, linuxRankItem{Key: key, Count: count, Banned: banned[key]})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Key < items[j].Key
	})
	return items[:min(len(items), 8)]
}

func parseLinuxSecurityEvents(journalOutput, fail2banLog string, now time.Time, limit int, bannedIPs map[string]bool, totalFailed int) LinuxSecurityEventsResponse {
	events := []config.SecurityEvent{}
	cutoff := now.Add(-24 * time.Hour)
	type actionKey struct {
		second                int64
		namespace, action, ip string
	}
	seen := make(map[actionKey]bool)
	add := func(ev config.SecurityEvent, ok bool) {
		if !ok || ev.Timestamp.Before(cutoff) || ev.Timestamp.After(now) {
			return
		}
		if ev.Action == "ban" || ev.Action == "unban" {
			key := actionKey{ev.Timestamp.Unix(), ev.Namespace, ev.Action, ev.IP}
			if seen[key] {
				return
			}
			seen[key] = true
		}
		// sshd may log both "Invalid user" and the password failure for one attempt.
		if n := len(events); n > 0 && ev.Username != "" {
			prev := events[n-1]
			if prev.Timestamp.Equal(ev.Timestamp) && prev.IP == ev.IP && prev.Username == ev.Username {
				if strings.HasPrefix(ev.Detail, "Invalid user ") {
					return
				}
				if strings.HasPrefix(prev.Detail, "Invalid user ") {
					events = events[:n-1]
				}
			}
		}
		ev.ID = fmt.Sprintf("%d-%d", ev.Timestamp.Unix(), len(events))
		events = append(events, ev)
	}
	// Prefer the millisecond timestamp when both sources report the same action.
	for line := range strings.SplitSeq(fail2banLog, "\n") {
		add(parseFail2BanLogEvent(line, now.Location()))
	}
	for line := range strings.SplitSeq(journalOutput, "\n") {
		add(parseJournalEvent(line))
	}
	stats := linuxEventStats(events, now, bannedIPs, totalFailed)
	slices.Reverse(events)
	slices.SortStableFunc(events, func(a, b config.SecurityEvent) int { return b.Timestamp.Compare(a.Timestamp) })
	if limit <= 0 {
		limit = 250
	}
	return LinuxSecurityEventsResponse{Items: events[:min(len(events), limit, 500)], Total: len(events), Stats: stats}
}

func linuxEventStats(events []config.SecurityEvent, now time.Time, bannedIPs map[string]bool, totalFailed int) LinuxSecurityStats {
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	hourStart := now.Truncate(time.Hour).Add(-23 * time.Hour)
	stats := LinuxSecurityStats{ActiveBans: len(bannedIPs), HourlyTrend: make([]linuxTrendPoint, 24)}
	for i := range stats.HourlyTrend {
		stats.HourlyTrend[i].Hour = hourStart.Add(time.Duration(i) * time.Hour).Format("15:00")
	}
	ips, users := map[string]int{}, map[string]int{}
	for _, ev := range events {
		switch ev.Action {
		case "auth_fail":
			stats.TotalFailures++
			if !ev.Timestamp.Before(startOfDay) {
				stats.TodayFailures++
			}
			ips[ev.IP]++
			if ev.Username != "" {
				users[ev.Username]++
			}
			i := int(ev.Timestamp.Truncate(time.Hour).Sub(hourStart) / time.Hour)
			if i >= 0 && i < len(stats.HourlyTrend) {
				stats.HourlyTrend[i].Count++
			}
		case "ban":
			if !ev.Timestamp.Before(startOfDay) {
				stats.TodayBans++
			}
		}
	}
	stats.TotalFailures = max(stats.TotalFailures, totalFailed)
	stats.TopIPs = linuxTopRank(ips, bannedIPs)
	stats.TopUsernames = linuxTopRank(users, nil)
	return stats
}

func fail2banModuleKey(name string) string {
	switch name {
	case "sshd":
		return "ssh"
	case panelJail:
		return "panel"
	default:
		return name
	}
}

func Fail2BanStatusSummary(status Fail2BanStatus) Fail2BanStatus {
	out := status
	out.JailItems = make([]JailStatus, len(status.JailItems))
	for i, jail := range status.JailItems {
		perm := jail.PermanentBanned
		if perm == 0 && len(jail.Bans) > 0 {
			for _, b := range jail.Bans {
				if b.Permanent {
					perm++
				}
			}
		}
		jail.PermanentBanned = perm
		jail.BannedIPs = []string{}
		jail.Bans = []Fail2BanBanRecord{}
		out.JailItems[i] = jail
	}
	return out
}

func FilterAndPaginateFail2BanBans(
	status Fail2BanStatus,
	panelBans []BanListItem,
	page, pageSize int,
	search, module string,
) PaginatedFail2BanBans {
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	if page <= 0 {
		page = 1
	}
	query := strings.ToLower(strings.TrimSpace(search))
	modFilter := strings.ToLower(strings.TrimSpace(module))

	totalBans := 0
	permanentBans := 0
	matched := make([]Fail2BanBanPageItem, 0, pageSize)

	matchAndCollect := func(item Fail2BanBanPageItem) {
		totalBans++
		if item.Permanent {
			permanentBans++
		}
		key := fail2banModuleKey(item.Source)
		if modFilter != "" && strings.ToLower(key) != modFilter {
			return
		}
		if query != "" {
			label := key
			if key == "panel" {
				label = "web 面板"
			}
			if !strings.Contains(strings.ToLower(item.IP), query) &&
				!strings.Contains(strings.ToLower(item.Source), query) &&
				!strings.Contains(strings.ToLower(item.Username), query) &&
				!strings.Contains(label, query) {
				return
			}
		}
		matched = append(matched, item)
	}

	if status.Active {
		for _, jail := range status.JailItems {
			if len(jail.Bans) > 0 {
				for _, b := range jail.Bans {
					matchAndCollect(Fail2BanBanPageItem{
						IP:         b.IP,
						Source:     jail.Name,
						FirewallOn: true,
						BannedAt:   b.BannedAt,
						ExpiresAt:  b.ExpiresAt,
						Permanent:  b.Permanent,
					})
				}
			} else {
				for _, ip := range jail.BannedIPs {
					matchAndCollect(Fail2BanBanPageItem{
						IP:         ip,
						Source:     jail.Name,
						FirewallOn: true,
					})
				}
			}
		}
	}

	for _, b := range panelBans {
		ip := b.Target
		if ip == "" {
			continue
		}
		expiresAt := ""
		if b.ExpiresAt != nil {
			expiresAt = b.ExpiresAt.Format(time.RFC3339)
		}
		matchAndCollect(Fail2BanBanPageItem{
			ID:         b.ID,
			IP:         ip,
			Source:     "panel",
			FirewallOn: false,
			Username:   b.Username,
			BannedAt:   b.BannedAt.Format(time.RFC3339),
			ExpiresAt:  expiresAt,
			Permanent:  b.Permanent,
		})
	}

	total := len(matched)
	totalPages := max(1, (total+pageSize-1)/pageSize)
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := min(total, start+pageSize)
	items := matched[start:end]
	if items == nil {
		items = []Fail2BanBanPageItem{}
	}

	return PaginatedFail2BanBans{
		Items:         items,
		Total:         total,
		Page:          page,
		PageSize:      pageSize,
		TotalBans:     totalBans,
		PermanentBans: permanentBans,
	}
}
