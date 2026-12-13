//go:build windows

package security

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
)

type ManualBanInput struct {
	Target          string `json:"target"`
	DurationSeconds int    `json:"durationSeconds"` // 0 = permanent
	BlockScope      string `json:"blockScope"`      // "all" or "port"
	TargetPort      int    `json:"targetPort"`      // required if blockScope == "port"
	Reason          string `json:"reason"`
	FirewallSync    *bool  `json:"firewallSync,omitempty"`
}

type RankItem struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Banned bool   `json:"banned,omitempty"`
}

type TrendPoint struct {
	Hour  string `json:"hour"`  // "HH:00"
	Count int    `json:"count"` // failure count in that hour
}

type SecurityStats struct {
	ActiveBans    int          `json:"activeBans"`
	PermanentBans int          `json:"permanentBans"`
	TodayFailures int          `json:"todayFailures"`
	TodayBans     int          `json:"todayBans"`
	TotalFailures int          `json:"totalFailures"`
	TopIPs        []RankItem   `json:"topIps"`
	TopUsernames  []RankItem   `json:"topUsernames"`
	HourlyTrend   []TrendPoint `json:"hourlyTrend"`
}

type Overview struct {
	Policy         config.SecurityConfig `json:"policy"`
	IsAdmin        bool                  `json:"isAdmin"`
	ClientIP       string                `json:"clientIp"`
	RDPPort        int                   `json:"rdpPort"`
	PanelPort      int                   `json:"panelPort"`
	FirewallStatus FirewallStatus        `json:"firewallStatus"`
	AuditStatus    AuditPolicyStatus     `json:"auditStatus"`
	MonitorStatus  MonitorStatus         `json:"monitorStatus"`
	Stats          SecurityStats         `json:"stats"`
}

type DashboardSummary struct {
	Enabled         bool `json:"enabled"`
	RDPEnabled      bool `json:"rdpEnabled"`
	ActiveBans      int  `json:"activeBans"`
	TodayBans       int  `json:"todayBans"`
	TodayFailures   int  `json:"todayFailures"`
	FirewallHealthy bool `json:"firewallHealthy"`
	AuditEnabled    bool `json:"auditEnabled"`
}

func (m *Manager) ManualBan(in ManualBanInput) (config.SecurityBan, error) {
	canonical, _, err := NormalizeTarget(in.Target)
	if err != nil {
		return config.SecurityBan{}, err
	}
	if TargetCoversLoopback(canonical) {
		return config.SecurityBan{}, errors.New("禁止封禁包含本机回环地址 (127.0.0.1 / ::1) 的目标")
	}

	// Refuse if target overlaps any explicit whitelist entry
	for _, w := range m.store.ListWhitelist() {
		if TargetsOverlap(canonical, w.Target) {
			return config.SecurityBan{}, fmt.Errorf("目标 %s 与白名单条目 %s 重叠，请先移除对应白名单后再封禁", canonical, w.Target)
		}
	}

	scope := strings.ToLower(strings.TrimSpace(in.BlockScope))
	if scope != "port" {
		scope = "all"
	}
	targetPort := 0
	if scope == "port" {
		if in.TargetPort < 1 || in.TargetPort > 65535 {
			return config.SecurityBan{}, errors.New("指定端口封禁时，端口必须在 1-65535 之间")
		}
		targetPort = in.TargetPort
	}

	if in.DurationSeconds < 0 {
		return config.SecurityBan{}, errors.New("封禁时长不能为负数（0 表示永久封禁）")
	}

	now := m.now()
	permanent := in.DurationSeconds == 0
	var expiresAt *time.Time
	if !permanent {
		t := now.Add(time.Duration(in.DurationSeconds) * time.Second)
		expiresAt = &t
	}

	fwOn := true
	if in.FirewallSync != nil {
		fwOn = *in.FirewallSync
	}

	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "管理员手动封禁"
	}

	ban := config.SecurityBan{
		ID:         config.GenerateID(),
		Target:     canonical,
		Namespace:  "manual",
		Source:     "manual",
		BlockScope: scope,
		TargetPort: targetPort,
		FailCount:  0,
		Reason:     reason,
		Permanent:  permanent,
		FirewallOn: fwOn,
		BannedAt:   now,
		ExpiresAt:  expiresAt,
	}

	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list)+1)
		for _, b := range list {
			if !isBanActive(b, now) {
				continue
			}
			// Replace existing duplicate target+scope+port
			if b.Target == ban.Target && b.BlockScope == ban.BlockScope && b.TargetPort == ban.TargetPort {
				continue
			}
			out = append(out, b)
		}
		out = append(out, ban)
		return out, nil
	}); err != nil {
		return config.SecurityBan{}, err
	}

	durDesc := "永久"
	if !permanent {
		durDesc = formatDurationCN(time.Duration(in.DurationSeconds) * time.Second)
	}
	m.appendEvent(config.SecurityEvent{
		ID:        config.GenerateID(),
		Timestamp: now,
		Namespace: "manual",
		Action:    "manual_ban",
		IP:        canonical,
		Detail:    fmt.Sprintf("%s（时长: %s）", reason, durDesc),
		Source:    "manual",
	})

	if fwOn {
		if syncErr := m.SyncFirewallNow(); syncErr != nil && !errors.Is(syncErr, firewall.ErrElevationRequired) {
			log.Printf("[security] manual ban firewall sync failed: %v", syncErr)
		}
	}

	return ban, nil
}

func (m *Manager) MakePermanent(id string) (config.SecurityBan, error) {
	var updated *config.SecurityBan
	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		for i := range list {
			if list[i].ID == id {
				list[i].Permanent = true
				list[i].ExpiresAt = nil
				cp := list[i]
				updated = &cp
				return list, nil
			}
		}
		return list, errors.New("封禁记录不存在")
	}); err != nil {
		return config.SecurityBan{}, err
	}

	m.appendEvent(config.SecurityEvent{
		ID:        config.GenerateID(),
		Timestamp: m.now(),
		Namespace: updated.Namespace,
		Action:    "manual_ban",
		IP:        updated.Target,
		Detail:    "已转为永久封禁",
		Source:    "manual",
	})

	if updated.FirewallOn {
		_ = m.SyncFirewallNow()
	}
	return *updated, nil
}

func (m *Manager) ListWhitelist() []config.WhitelistEntry {
	list := m.store.ListWhitelist()
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list
}

func (m *Manager) AddWhitelist(target, remark string) (config.WhitelistEntry, int, error) {
	canonical, _, err := NormalizeTarget(target)
	if err != nil {
		return config.WhitelistEntry{}, 0, err
	}

	entry := config.WhitelistEntry{
		ID:        config.GenerateID(),
		Target:    canonical,
		Remark:    strings.TrimSpace(remark),
		CreatedAt: m.now(),
	}

	if err := m.store.SaveWhitelist(func(list []config.WhitelistEntry) ([]config.WhitelistEntry, error) {
		for _, existing := range list {
			if strings.EqualFold(existing.Target, canonical) {
				return list, fmt.Errorf("白名单中已存在 %s", canonical)
			}
		}
		return append(list, entry), nil
	}); err != nil {
		return config.WhitelistEntry{}, 0, err
	}

	// Automatically unban any active bans covered by or overlapping this whitelist entry
	unbanned := 0
	_ = m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			if TargetsOverlap(b.Target, canonical) {
				unbanned++
				continue
			}
			out = append(out, b)
		}
		return out, nil
	})

	if unbanned > 0 {
		_ = m.SyncFirewallNow()
	}

	return entry, unbanned, nil
}

func (m *Manager) DeleteWhitelist(id string) error {
	return m.store.SaveWhitelist(func(list []config.WhitelistEntry) ([]config.WhitelistEntry, error) {
		out := make([]config.WhitelistEntry, 0, len(list))
		found := false
		for _, e := range list {
			if e.ID == id {
				found = true
				continue
			}
			out = append(out, e)
		}
		if !found {
			return list, errors.New("白名单记录不存在")
		}
		return out, nil
	})
}

func (m *Manager) UpdatePolicy(next config.SecurityConfig) (config.SecurityConfig, error) {
	validateJail := func(name string, p *config.JailPolicy) error {
		if p.FindTimeSeconds < 10 || p.FindTimeSeconds > 86400*7 {
			return fmt.Errorf("%s 统计窗口必须在 10 秒至 7 天之间", name)
		}
		if p.MaxRetry < 1 || p.MaxRetry > 1000 {
			return fmt.Errorf("%s 最大失败次数必须在 1-1000 之间", name)
		}
		if p.BanDurationSeconds < 0 || p.BanDurationSeconds > 86400*3650 {
			return fmt.Errorf("%s 封禁时长不合法（0 表示永久）", name)
		}
		if p.BlockScope != "all" && p.BlockScope != "port" {
			return fmt.Errorf("%s 封禁粒度仅支持 all 或 port", name)
		}
		return nil
	}

	if err := validateJail("RDP", &next.RDP); err != nil {
		return config.SecurityConfig{}, err
	}
	if err := validateJail("SSH", &next.SSH); err != nil {
		return config.SecurityConfig{}, err
	}
	if err := validateJail("面板登录", &next.Panel); err != nil {
		return config.SecurityConfig{}, err
	}
	next.Initialized = true

	if err := m.store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Security = next
		return nil
	}); err != nil {
		return config.SecurityConfig{}, err
	}

	return next, nil
}

// OnPortChanged updates active port-scoped bans for a service (e.g. RDP or SSH) when its port changes.
func (m *Manager) OnPortChanged(namespace string, newPort int) {
	if newPort < 1 || newPort > 65535 {
		return
	}
	changed := false
	_ = m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		for i := range list {
			if strings.EqualFold(list[i].Namespace, namespace) && list[i].BlockScope == "port" && list[i].TargetPort != newPort {
				list[i].TargetPort = newPort
				changed = true
			}
		}
		return list, nil
	})
	if changed {
		m.triggerFirewallSyncAsync()
	}
}

func (m *Manager) ListEvents(namespace, action, search string, limit int) []config.SecurityEvent {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	events := m.store.ListSecurityEvents()
	q := strings.ToLower(strings.TrimSpace(search))

	// Return newest first
	out := make([]config.SecurityEvent, 0, min(len(events), limit))
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if namespace != "" && !strings.EqualFold(ev.Namespace, namespace) {
			continue
		}
		if action != "" && !strings.EqualFold(ev.Action, action) {
			continue
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(ev.IP), q) &&
				!strings.Contains(strings.ToLower(ev.Username), q) &&
				!strings.Contains(strings.ToLower(ev.Detail), q) {
				continue
			}
		}
		out = append(out, ev)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (m *Manager) ClearEvents() error {
	return m.store.SaveSecurityEvents(func(_ []config.SecurityEvent) ([]config.SecurityEvent, error) {
		return []config.SecurityEvent{}, nil
	})
}

func (m *Manager) Overview(clientIP string) Overview {
	cfg := m.store.GetConfig().Security
	stats := m.computeStats()
	fwStatus := m.fw.Status()
	auditStatus := CheckLogonAuditPolicy()

	m.monMu.RLock()
	mon := m.monStat
	m.monMu.RUnlock()

	_, normClient, ok := NormalizeIP(clientIP)
	if !ok {
		normClient = clientIP
	}

	return Overview{
		Policy:         cfg,
		IsAdmin:        CanSyncSecurityFirewall(),
		ClientIP:       normClient,
		RDPPort:        m.RDPPort(),
		PanelPort:      m.PanelPort(),
		FirewallStatus: fwStatus,
		AuditStatus:    auditStatus,
		MonitorStatus:  mon,
		Stats:          stats,
	}
}

func (m *Manager) DashboardSummary() DashboardSummary {
	cfg := m.store.GetConfig().Security
	stats := m.computeStats()
	fwStatus := m.fw.Status()
	auditStatus := CheckLogonAuditPolicy()
	return DashboardSummary{
		Enabled:         cfg.RDP.Enabled || cfg.SSH.Enabled || cfg.Panel.Enabled,
		RDPEnabled:      cfg.RDP.Enabled,
		ActiveBans:      stats.ActiveBans,
		TodayBans:       stats.TodayBans,
		TodayFailures:   stats.TodayFailures,
		FirewallHealthy: fwStatus.ActiveEnabled,
		AuditEnabled:    !auditStatus.Checked || auditStatus.LogonFailureAuditEnabled,
	}
}

func (m *Manager) computeStats() SecurityStats {
	now := m.now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	activeBans := m.ListBans("")
	bannedSet := make(map[string]bool, len(activeBans))
	permCount := 0
	for _, b := range activeBans {
		bannedSet[b.Target] = true
		if b.Permanent {
			permCount++
		}
	}

	events := m.store.ListSecurityEvents()
	ipCounts := make(map[string]int)
	userCounts := make(map[string]int)
	todayFailures := 0
	todayBans := 0
	totalFailures := 0

	// 24-hour rolling hourly buckets ending at current hour
	currentHour := now.Truncate(time.Hour)
	hourStart := currentHour.Add(-23 * time.Hour)
	hourBuckets := make([]int, 24)

	for _, ev := range events {
		switch ev.Action {
		case "auth_fail":
			totalFailures++
			if !ev.Timestamp.Before(startOfDay) {
				todayFailures++
			}
			if ev.IP != "" {
				ipCounts[ev.IP]++
			}
			if u := strings.TrimSpace(ev.Username); u != "" {
				userCounts[u]++
			}
			evHour := ev.Timestamp.Truncate(time.Hour)
			if !evHour.Before(hourStart) && !evHour.After(currentHour) {
				idx := int(evHour.Sub(hourStart) / time.Hour)
				if idx >= 0 && idx < 24 {
					hourBuckets[idx]++
				}
			}
		case "ban", "manual_ban":
			if !ev.Timestamp.Before(startOfDay) {
				todayBans++
			}
		}
	}

	trend := make([]TrendPoint, 24)
	for i := 0; i < 24; i++ {
		t := hourStart.Add(time.Duration(i) * time.Hour)
		trend[i] = TrendPoint{
			Hour:  t.Format("15:00"),
			Count: hourBuckets[i],
		}
	}

	return SecurityStats{
		ActiveBans:    len(activeBans),
		PermanentBans: permCount,
		TodayFailures: todayFailures,
		TodayBans:     todayBans,
		TotalFailures: totalFailures,
		TopIPs:        topRank(ipCounts, 8, bannedSet),
		TopUsernames:  topRank(userCounts, 8, nil),
		HourlyTrend:   trend,
	}
}

func topRank(counts map[string]int, limit int, banned map[string]bool) []RankItem {
	items := make([]RankItem, 0, len(counts))
	for k, c := range counts {
		items = append(items, RankItem{
			Key:    k,
			Count:  c,
			Banned: banned != nil && banned[k],
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Key < items[j].Key
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}
