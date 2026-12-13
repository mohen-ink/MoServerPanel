package security

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
)

const maxRetainedEvents = 2000

// PortResolver dynamically supplies current listening ports for RDP, SSH, and Panel
// so port-scoped Fail2Ban firewall rules always target the active service ports.
type PortResolver interface {
	RDPPort() int
	SSHPort() int
	PanelPort() int
}

type BanListItem struct {
	ID          string     `json:"id"`
	Target      string     `json:"target"`
	IP          string     `json:"ip"` // alias of Target for backward compatibility with BanEntry
	Namespace   string     `json:"namespace"`
	Source      string     `json:"source"`
	BlockScope  string     `json:"blockScope"`
	TargetPort  int        `json:"targetPort,omitempty"`
	FailCount   int        `json:"failCount"`
	Username    string     `json:"username,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	Permanent   bool       `json:"permanent"`
	FirewallOn  bool       `json:"firewallOn"`
	BannedAt    time.Time  `json:"bannedAt"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	BannedUntil *time.Time `json:"bannedUntil,omitempty"` // alias of ExpiresAt for backward compatibility
}

type attemptStamp struct {
	ts       time.Time
	username string
}

type Manager struct {
	store *config.Store
	platformState
	ports    PortResolver
	nowFn    func() time.Time
	mu       sync.Mutex
	attempts map[string][]attemptStamp // key: namespace + "|" + ip
}

func NewManager(store *config.Store, ports PortResolver) *Manager {
	return &Manager{
		store:         store,
		platformState: newPlatformState(),
		ports:         ports,
		nowFn:         time.Now,
		attempts:      make(map[string][]attemptStamp),
	}
}

func (m *Manager) now() time.Time {
	return m.nowFn()
}

func (m *Manager) Start(ctx context.Context) {
	m.PruneExpired(false)
	go m.expiryLoop(ctx)
	m.startPlatform(ctx)
}

func (m *Manager) expiryLoop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			cutoff := m.now().Add(-7 * 24 * time.Hour)
			for key, list := range m.attempts {
				if len(list) == 0 || list[len(list)-1].ts.Before(cutoff) {
					delete(m.attempts, key)
				}
			}
			m.mu.Unlock()
			if removed := m.PruneExpired(true); removed > 0 {
				m.triggerFirewallSyncAsync()
			}
		}
	}
}

// IsWhitelisted reports whether ipStr is exempt from banning (loopback, optional private LAN, or custom whitelist).
func (m *Manager) IsWhitelisted(ipStr string) (bool, string) {
	addr, _, ok := NormalizeIP(ipStr)
	if !ok {
		return false, ""
	}
	if IsLoopbackOrUnspecified(addr) {
		return true, "本机回环地址"
	}
	cfg := m.store.GetConfig().Security
	if cfg.IgnorePrivateIPs && IsPrivateOrLinkLocal(addr) {
		return true, "局域网私网段豁免"
	}
	for _, w := range m.store.ListWhitelist() {
		if TargetContainsIP(w.Target, addr) {
			if w.Remark != "" {
				return true, "白名单: " + w.Remark
			}
			return true, "白名单: " + w.Target
		}
	}
	return false, ""
}

// IsBanned implements auth.BruteForceBackend.
func (m *Manager) IsBanned(namespace, ipStr string) (bool, time.Duration) {
	addr, _, ok := NormalizeIP(ipStr)
	if !ok {
		return false, 0
	}
	if exempt, _ := m.IsWhitelisted(addr.String()); exempt {
		return false, 0
	}

	now := m.now()
	var bestRem time.Duration
	banned := false

	for _, b := range m.store.ListSecurityBans() {
		if !isBanActive(b, now) {
			continue
		}
		if b.BlockScope != "all" && b.Namespace != "manual" && namespace != "" && b.Namespace != namespace {
			continue
		}
		if !TargetContainsIP(b.Target, addr) {
			continue
		}
		banned = true
		if b.Permanent || b.ExpiresAt == nil {
			return true, 0
		}
		rem := b.ExpiresAt.Sub(now)
		if rem > bestRem {
			bestRem = rem
		}
	}
	return banned, bestRem
}

// RecordFailure implements auth.BruteForceBackend.
func (m *Manager) RecordFailure(namespace, ipStr, username, source, detail string) (bool, time.Duration) {
	return m.RecordFailureAt(namespace, ipStr, username, source, detail, m.now())
}

func (m *Manager) RecordFailureAt(namespace, ipStr, username, source, detail string, ts time.Time) (bool, time.Duration) {
	addr, normIP, ok := NormalizeIP(ipStr)
	if !ok {
		return false, 0
	}
	if IsLoopbackOrUnspecified(addr) {
		return false, 0
	}

	if exempt, why := m.IsWhitelisted(normIP); exempt {
		m.appendEvent(config.SecurityEvent{
			ID:        config.GenerateID(),
			Timestamp: ts,
			Namespace: namespace,
			Action:    "auth_fail",
			IP:        normIP,
			Username:  strings.TrimSpace(username),
			Detail:    strings.TrimSpace(detail) + "（已豁免: " + why + "）",
			Source:    source,
		})
		return false, 0
	}

	m.appendEvent(config.SecurityEvent{
		ID:        config.GenerateID(),
		Timestamp: ts,
		Namespace: namespace,
		Action:    "auth_fail",
		IP:        normIP,
		Username:  strings.TrimSpace(username),
		Detail:    strings.TrimSpace(detail),
		Source:    source,
	})

	policy := m.policyForNamespace(namespace)
	if !policy.Enabled {
		return false, 0
	}

	// If already actively banned for this scope, no need to re-ban.
	if already, rem := m.IsBanned(namespace, normIP); already {
		return true, rem
	}

	findWindow := time.Duration(policy.FindTimeSeconds) * time.Second
	if findWindow <= 0 {
		findWindow = 10 * time.Minute
	}
	maxRetry := policy.MaxRetry
	if maxRetry <= 0 {
		maxRetry = 5
	}

	key := namespace + "|" + normIP
	m.mu.Lock()
	cutoff := ts.Add(-findWindow)
	prev := m.attempts[key]
	if len(prev) == 0 && len(m.attempts) >= 8192 {
		for candidate := range m.attempts {
			delete(m.attempts, candidate)
			break
		}
	}
	valid := prev[:0]
	for _, a := range prev {
		if !a.ts.Before(cutoff) {
			valid = append(valid, a)
		}
	}
	valid = append(valid, attemptStamp{ts: ts, username: strings.TrimSpace(username)})
	m.attempts[key] = valid
	failCount := len(valid)
	lastUser := strings.TrimSpace(username)
	if lastUser == "" {
		for i := len(valid) - 1; i >= 0; i-- {
			if valid[i].username != "" {
				lastUser = valid[i].username
				break
			}
		}
	}
	triggered := failCount >= maxRetry
	if triggered {
		delete(m.attempts, key)
	}
	m.mu.Unlock()

	if !triggered {
		return false, 0
	}

	return m.applyAutoBan(namespace, normIP, lastUser, failCount, policy)
}

func (m *Manager) applyAutoBan(namespace, normIP, username string, failCount int, policy config.JailPolicy) (bool, time.Duration) {
	now := m.now()
	permanent := policy.BanDurationSeconds <= 0
	var expiresAt *time.Time
	var dur time.Duration
	if !permanent {
		dur = time.Duration(policy.BanDurationSeconds) * time.Second
		t := now.Add(dur)
		expiresAt = &t
	}

	scope := policy.BlockScope
	if scope != "port" {
		scope = "all"
	}
	targetPort := 0
	if scope == "port" {
		targetPort = m.portForNamespace(namespace)
		if targetPort <= 0 {
			scope = "all"
		}
	}

	ban := config.SecurityBan{
		ID:         config.GenerateID(),
		Target:     normIP,
		Namespace:  namespace,
		Source:     "auto",
		BlockScope: scope,
		TargetPort: targetPort,
		FailCount:  failCount,
		Username:   username,
		Reason:     fmt.Sprintf("%s 连续失败 %d 次触发自动封禁", namespaceLabel(namespace), failCount),
		Permanent:  permanent,
		FirewallOn: policy.FirewallSync && syncAutoBans,
		BannedAt:   now,
		ExpiresAt:  expiresAt,
	}

	_ = m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list)+1)
		for _, existing := range list {
			if !isBanActive(existing, now) {
				continue
			}
			// Replace existing active ban for same target + namespace
			if existing.Target == ban.Target && existing.Namespace == ban.Namespace {
				continue
			}
			out = append(out, existing)
		}
		out = append(out, ban)
		return out, nil
	})

	durDesc := "永久封禁"
	if !permanent {
		durDesc = fmt.Sprintf("封禁 %s", formatDurationCN(dur))
	}
	scopeDesc := "全端口"
	if scope == "port" && targetPort > 0 {
		scopeDesc = fmt.Sprintf("端口 %d", targetPort)
	}

	m.appendEvent(config.SecurityEvent{
		ID:        config.GenerateID(),
		Timestamp: now,
		Namespace: namespace,
		Action:    "ban",
		IP:        normIP,
		Username:  username,
		Detail:    fmt.Sprintf("触发自动封禁（失败 %d 次，%s，%s）", failCount, scopeDesc, durDesc),
		Source:    namespace,
	})

	if ban.FirewallOn {
		m.triggerFirewallSyncAsync()
	}

	return true, dur
}

// RecordSuccess implements auth.BruteForceBackend.
func (m *Manager) RecordSuccess(namespace, ipStr, username string) {
	_, normIP, ok := NormalizeIP(ipStr)
	if !ok {
		return
	}
	m.mu.Lock()
	delete(m.attempts, namespace+"|"+normIP)
	m.mu.Unlock()
}

// UnbanTarget implements auth.BruteForceBackend (unbans matching IP/CIDR, optionally scoped by namespace).
func (m *Manager) UnbanTarget(namespace, target string) error {
	norm := strings.TrimSpace(target)
	if c, _, err := NormalizeTarget(norm); err == nil {
		norm = c
	}

	removedCount := 0
	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			matchTarget := strings.EqualFold(b.Target, norm)
			matchNS := namespace == "" || strings.EqualFold(b.Namespace, namespace)
			if matchTarget && matchNS {
				removedCount++
				continue
			}
			out = append(out, b)
		}
		return out, nil
	}); err != nil {
		return err
	}

	m.mu.Lock()
	if namespace != "" {
		delete(m.attempts, namespace+"|"+norm)
	} else {
		for _, ns := range []string{"rdp", "ssh", "panel"} {
			delete(m.attempts, ns+"|"+norm)
		}
	}
	m.mu.Unlock()

	if removedCount > 0 {
		m.appendEvent(config.SecurityEvent{
			ID:        config.GenerateID(),
			Timestamp: m.now(),
			Namespace: defaultString(namespace, "manual"),
			Action:    "unban",
			IP:        norm,
			Detail:    "手动解封",
			Source:    "manual",
		})
		if err := m.syncFirewallAfterUnban(); err != nil {
			log.Printf("[security] unban target firewall sync failed: %v", err)
		}
	}
	return nil
}

// ListActiveBanEntries implements auth.BruteForceBackend for backward-compatible consumers.
func (m *Manager) ListActiveBanEntries(namespace string) []auth.BanEntry {
	items := m.ListBans(namespace)
	out := make([]auth.BanEntry, 0, len(items))
	for _, b := range items {
		until := time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC)
		if b.ExpiresAt != nil {
			until = *b.ExpiresAt
		}
		out = append(out, auth.BanEntry{
			Namespace:   b.Namespace,
			IP:          b.Target,
			FailCount:   b.FailCount,
			BannedUntil: until,
		})
	}
	return out
}

func (m *Manager) ListBans(namespace string) []BanListItem {
	now := m.now()
	raw := m.store.ListSecurityBans()
	out := make([]BanListItem, 0, len(raw))
	for _, b := range raw {
		if !isBanActive(b, now) {
			continue
		}
		if namespace != "" && !strings.EqualFold(b.Namespace, namespace) {
			continue
		}
		out = append(out, BanListItem{
			ID:          b.ID,
			Target:      b.Target,
			IP:          b.Target,
			Namespace:   b.Namespace,
			Source:      b.Source,
			BlockScope:  b.BlockScope,
			TargetPort:  b.TargetPort,
			FailCount:   b.FailCount,
			Username:    b.Username,
			Reason:      b.Reason,
			Permanent:   b.Permanent,
			FirewallOn:  b.FirewallOn,
			BannedAt:    b.BannedAt,
			ExpiresAt:   b.ExpiresAt,
			BannedUntil: b.ExpiresAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].BannedAt.After(out[j].BannedAt)
	})
	return out
}

func (m *Manager) UnbanByID(id string) error {
	var removed *config.SecurityBan
	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			if b.ID == id {
				cp := b
				removed = &cp
				continue
			}
			out = append(out, b)
		}
		if removed == nil {
			return list, errors.New("封禁记录不存在")
		}
		return out, nil
	}); err != nil {
		return err
	}

	m.mu.Lock()
	for _, ns := range []string{"rdp", "ssh", "panel"} {
		delete(m.attempts, ns+"|"+removed.Target)
	}
	m.mu.Unlock()

	m.appendEvent(config.SecurityEvent{
		ID:        config.GenerateID(),
		Timestamp: m.now(),
		Namespace: removed.Namespace,
		Action:    "unban",
		IP:        removed.Target,
		Detail:    "管理员手动解封",
		Source:    "manual",
	})

	if err := m.syncFirewallAfterUnban(); err != nil {
		log.Printf("[security] unban firewall sync failed: %v", err)
	}
	return nil
}

func (m *Manager) UnbanAll() (int, error) {
	count := 0
	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		count = len(list)
		return []config.SecurityBan{}, nil
	}); err != nil {
		return 0, err
	}

	m.mu.Lock()
	m.attempts = make(map[string][]attemptStamp)
	m.mu.Unlock()

	if count > 0 {
		m.appendEvent(config.SecurityEvent{
			ID:        config.GenerateID(),
			Timestamp: m.now(),
			Namespace: "manual",
			Action:    "unban",
			IP:        "*",
			Detail:    fmt.Sprintf("已清空全部 %d 条封禁记录", count),
			Source:    "manual",
		})
	}

	return count, m.syncFirewallAfterUnban()
}

func (m *Manager) PruneExpired(logUnban bool) int {
	now := m.now()
	needsPrune := false
	for _, ban := range m.store.ListSecurityBans() {
		if !isBanActive(ban, now) {
			needsPrune = true
			break
		}
	}
	if !needsPrune {
		return 0
	}
	var expired []config.SecurityBan

	_ = m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			if isBanActive(b, now) {
				out = append(out, b)
			} else {
				expired = append(expired, b)
			}
		}
		if len(expired) == 0 {
			return list, nil
		}
		return out, nil
	})

	if logUnban && len(expired) > 0 {
		for _, b := range expired {
			m.appendEvent(config.SecurityEvent{
				ID:        config.GenerateID(),
				Timestamp: now,
				Namespace: b.Namespace,
				Action:    "unban",
				IP:        b.Target,
				Detail:    "封禁到期自动解封",
				Source:    "auto",
			})
		}
	}
	return len(expired)
}

func (m *Manager) PanelPort() int {
	if m.ports != nil {
		if p := m.ports.PanelPort(); p > 0 {
			return p
		}
	}
	return m.store.GetConfig().Port
}

// UnbanCLI removes matching persisted bans when the panel is offline.
func UnbanCLI(store *config.Store, target string, rdpPort int) (int, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return 0, errors.New("请指定要解封的 IP/网段，或使用 all 清空全部封禁")
	}

	all := strings.EqualFold(target, "all")
	if !all {
		canonical, _, err := NormalizeTarget(target)
		if err != nil {
			return 0, err
		}
		target = canonical
	}

	removed := 0
	if err := store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			if all || TargetsOverlap(b.Target, target) {
				removed++
				continue
			}
			out = append(out, b)
		}
		return out, nil
	}); err != nil {
		return 0, err
	}
	return removed, syncFirewallAfterUnbanCLI(store, rdpPort)
}

func (m *Manager) appendEvent(ev config.SecurityEvent) {
	_ = m.store.SaveSecurityEvents(func(events []config.SecurityEvent) ([]config.SecurityEvent, error) {
		events = append(events, ev)
		if len(events) > maxRetainedEvents {
			events = events[len(events)-maxRetainedEvents:]
		}
		return events, nil
	})
}

func (m *Manager) policyForNamespace(ns string) config.JailPolicy {
	cfg := m.store.GetConfig().Security
	switch strings.ToLower(strings.TrimSpace(ns)) {
	case "rdp":
		return cfg.RDP
	case "ssh":
		return cfg.SSH
	case "panel":
		return cfg.Panel
	default:
		return config.JailPolicy{}
	}
}

func (m *Manager) portForNamespace(ns string) int {
	if m.ports == nil {
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(ns)) {
	case "rdp":
		return m.ports.RDPPort()
	case "ssh":
		return m.ports.SSHPort()
	case "panel":
		return m.ports.PanelPort()
	default:
		return 0
	}
}

func isBanActive(b config.SecurityBan, now time.Time) bool {
	if b.Permanent || b.ExpiresAt == nil {
		return true
	}
	return now.Before(*b.ExpiresAt)
}

func namespaceLabel(ns string) string {
	switch strings.ToLower(ns) {
	case "rdp":
		return "RDP 远程桌面"
	case "ssh":
		return "内置 SSH"
	case "panel":
		return "Web 面板"
	default:
		return ns
	}
}

func formatDurationCN(d time.Duration) string {
	secs := int(d.Seconds())
	if secs <= 0 {
		return "永久"
	}
	if secs%86400 == 0 {
		return fmt.Sprintf("%d 天", secs/86400)
	}
	if secs%3600 == 0 {
		return fmt.Sprintf("%d 小时", secs/3600)
	}
	if secs%60 == 0 {
		return fmt.Sprintf("%d 分钟", secs/60)
	}
	return fmt.Sprintf("%d 秒", secs)
}

func defaultString(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
