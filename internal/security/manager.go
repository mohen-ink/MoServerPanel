package security

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
)

const (
	maxRetainedEvents  = 2000
	firewallChunkLimit = 200
	crossSourceDedup   = 2500 * time.Millisecond
)

// PortResolver dynamically supplies current listening ports for RDP, SSH, and Panel
// so port-scoped Fail2Ban firewall rules always target the active service ports.
type PortResolver interface {
	RDPPort() int
	SSHPort() int
	PanelPort() int
}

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

type MonitorStatus struct {
	SecurityChannelActive  bool   `json:"securityChannelActive"`
	SecurityChannelError   string `json:"securityChannelError,omitempty"`
	RdpCoreTSChannelActive bool   `json:"rdpCoreTsChannelActive"`
	RdpCoreTSChannelError  string `json:"rdpCoreTsChannelError,omitempty"`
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
	store    *config.Store
	fw       FirewallBackend
	ports    PortResolver
	nowFn    func() time.Time
	mu       sync.Mutex
	attempts map[string][]attemptStamp // key: namespace + "|" + ip

	// Cross-source 1-to-1 dedup queues for RDP (Security 4625 <-> RdpCoreTS 140)
	pending4625 map[string][]time.Time
	pending140  map[string][]time.Time

	syncCh  chan struct{}
	monMu   sync.RWMutex
	monStat MonitorStatus
}

func NewManager(store *config.Store, fw FirewallBackend, ports PortResolver) *Manager {
	if fw == nil {
		fw = platformFirewall()
	}
	return &Manager{
		store:       store,
		fw:          fw,
		ports:       ports,
		nowFn:       time.Now,
		attempts:    make(map[string][]attemptStamp),
		pending4625: make(map[string][]time.Time),
		pending140:  make(map[string][]time.Time),
		syncCh:      make(chan struct{}, 1),
	}
}

func (m *Manager) now() time.Time {
	return m.nowFn()
}

// Start launches background reconciliation, expiry reaping, debounced firewall sync,
// and native Windows Event Log subscriptions for RDP brute-force protection.
func (m *Manager) Start(ctx context.Context) {
	// 1. Prune expired persisted bans and sync Windows Firewall on startup.
	_ = m.PruneExpired(false)
	go m.expiryLoop(ctx)
	if !nativeSync {
		return
	}
	if CanSyncSecurityFirewall() {
		if err := m.SyncFirewallNow(); err != nil {
			log.Printf("[security] startup firewall sync warning: %v", err)
		}
	}

	// 2. Debounced firewall sync worker (batches rapid auto-bans into 1 fast COM call).
	go m.syncLoop(ctx)

	go m.startEVTXMonitors(ctx)
}

func (m *Manager) syncLoop(ctx context.Context) {
	var timer *time.Timer
	var timerC <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-m.syncCh:
			if timer == nil {
				timer = time.NewTimer(350 * time.Millisecond)
				timerC = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(350 * time.Millisecond)
			}
		case <-timerC:
			timer = nil
			timerC = nil
			if CanSyncSecurityFirewall() {
				if err := m.SyncFirewallNow(); err != nil {
					log.Printf("[security] firewall sync error: %v", err)
				}
			}
		}
	}
}

func (m *Manager) triggerFirewallSyncAsync() {
	if !nativeSync {
		return
	}
	select {
	case m.syncCh <- struct{}{}:
	default:
	}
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

func (m *Manager) startEVTXMonitors(ctx context.Context) {
	// Initial lookback scan within current RDP findTime window so ongoing attacks are caught immediately.
	m.scanRecentRDPEvents()

	// Subscribe Security 4625 (live push via wevtapi SignalEvent)
	go m.runChannelSubscription(
		ctx,
		ChannelSecurity,
		"*[System[(EventID=4625)]]",
		func(active bool, errStr string) {
			m.monMu.Lock()
			m.monStat.SecurityChannelActive = active
			m.monStat.SecurityChannelError = errStr
			m.monMu.Unlock()
		},
		func(rawXML string) {
			if ev, ok := ParseSecurity4625XML(rawXML); ok {
				m.handleRDPEvent(ev)
			}
		},
	)

	// Subscribe RdpCoreTS 140 (fallback/supplement that works even if 4625 audit policy is off)
	go m.runChannelSubscription(
		ctx,
		ChannelRdpCoreTS,
		"*[System[(EventID=140)]]",
		func(active bool, errStr string) {
			m.monMu.Lock()
			m.monStat.RdpCoreTSChannelActive = active
			m.monStat.RdpCoreTSChannelError = errStr
			m.monMu.Unlock()
		},
		func(rawXML string) {
			if ev, ok := ParseRdpCoreTS140XML(rawXML); ok {
				m.handleRDPEvent(ev)
			}
		},
	)
}

func (m *Manager) runChannelSubscription(
	ctx context.Context,
	channel, xpath string,
	setStatus func(active bool, errStr string),
	onXML func(string),
) {
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		setStatus(true, "")
		err := SubscribeEventsXML(ctx, channel, xpath, onXML)
		if ctx.Err() != nil {
			setStatus(false, "")
			return
		}
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		setStatus(false, errMsg)
		log.Printf("[security] event monitor (%s) stopped: %v (retrying in %s)", channel, err, backoff)

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (m *Manager) scanRecentRDPEvents() {
	cfg := m.store.GetConfig().Security
	if !cfg.RDP.Enabled {
		return
	}
	windowSec := cfg.RDP.FindTimeSeconds
	if windowSec <= 0 {
		windowSec = 600
	}
	cutoff := m.now().Add(-time.Duration(windowSec) * time.Second)
	ms := int64(windowSec) * 1000

	var collected []ParsedLoginEvent

	if xmls, err := QueryEventsXML(
		ChannelSecurity,
		fmt.Sprintf("*[System[(EventID=4625) and TimeCreated[timediff(@SystemTime) <= %d]]]", ms),
		200,
		false,
	); err == nil {
		for _, raw := range xmls {
			if ev, ok := ParseSecurity4625XML(raw); ok && !ev.Timestamp.Before(cutoff) {
				collected = append(collected, ev)
			}
		}
	}

	if xmls, err := QueryEventsXML(
		ChannelRdpCoreTS,
		fmt.Sprintf("*[System[(EventID=140) and TimeCreated[timediff(@SystemTime) <= %d]]]", ms),
		200,
		false,
	); err == nil {
		for _, raw := range xmls {
			if ev, ok := ParseRdpCoreTS140XML(raw); ok && !ev.Timestamp.Before(cutoff) {
				collected = append(collected, ev)
			}
		}
	}

	sort.Slice(collected, func(i, j int) bool {
		return collected[i].Timestamp.Before(collected[j].Timestamp)
	})

	// Seed attempt windows without spamming duplicate events already persisted before restart.
	existingEvents := m.store.ListSecurityEvents()
	lastStoredAt := time.Time{}
	for _, e := range existingEvents {
		if e.Namespace == "rdp" && e.Timestamp.After(lastStoredAt) {
			lastStoredAt = e.Timestamp
		}
	}

	for _, ev := range collected {
		if !lastStoredAt.IsZero() && !ev.Timestamp.After(lastStoredAt) {
			continue
		}
		m.handleRDPEvent(ev)
	}
}

// handleRDPEvent applies cross-source deduplication between Security 4625 and RdpCoreTS 140
// so a single failed RDP authentication emitting both events is counted exactly once.
func (m *Manager) handleRDPEvent(ev ParsedLoginEvent) {
	if ev.IP == "" {
		return
	}

	isDup := m.consumeCrossSourceDedup(ev.Source, ev.IP, ev.Timestamp)
	if isDup {
		// If 4625 arrived right after 140, enrich the latest event's username if empty.
		if ev.Source == "evtx:4625" && ev.Username != "" {
			m.enrichLatestRDPEventUsername(ev.IP, ev.Username, ev.Detail)
		}
		return
	}

	m.RecordFailureAt("rdp", ev.IP, ev.Username, ev.Source, ev.Detail, ev.Timestamp)
}

func (m *Manager) consumeCrossSourceDedup(source, ip string, ts time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	prune := func(list []time.Time) []time.Time {
		out := list[:0]
		for _, t := range list {
			diff := ts.Sub(t)
			if diff < 0 {
				diff = -diff
			}
			if diff <= crossSourceDedup*4 {
				out = append(out, t)
			}
		}
		return out
	}

	consumeMatch := func(other map[string][]time.Time) bool {
		list := prune(other[ip])
		for i, t := range list {
			diff := ts.Sub(t)
			if diff < 0 {
				diff = -diff
			}
			if diff <= crossSourceDedup {
				// Consume 1-to-1 match
				list = append(list[:i], list[i+1:]...)
				other[ip] = list
				return true
			}
		}
		other[ip] = list
		return false
	}

	switch source {
	case "evtx:4625":
		if consumeMatch(m.pending140) {
			return true
		}
		m.pending4625[ip] = append(prune(m.pending4625[ip]), ts)
		return false
	case "evtx:140":
		if consumeMatch(m.pending4625) {
			return true
		}
		m.pending140[ip] = append(prune(m.pending140[ip]), ts)
		return false
	default:
		return false
	}
}

func (m *Manager) enrichLatestRDPEventUsername(ip, username, detail string) {
	_ = m.store.SaveSecurityEvents(func(events []config.SecurityEvent) ([]config.SecurityEvent, error) {
		for i := len(events) - 1; i >= 0 && i >= len(events)-20; i-- {
			if events[i].Namespace == "rdp" && events[i].IP == ip && events[i].Action == "auth_fail" {
				if events[i].Username == "" {
					events[i].Username = username
					if detail != "" {
						events[i].Detail = detail
					}
				}
				break
			}
		}
		return events, nil
	})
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
		FirewallOn: policy.FirewallSync && (nativeSync || namespace != "panel"),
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
	var removedTargets []string
	if err := m.store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			matchTarget := strings.EqualFold(b.Target, norm)
			matchNS := namespace == "" || strings.EqualFold(b.Namespace, namespace)
			if matchTarget && matchNS {
				removedCount++
				removedTargets = append(removedTargets, b.Target)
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
		if nativeSync {
			if err := m.SyncFirewallNow(); err != nil && !errors.Is(err, firewall.ErrElevationRequired) {
				log.Printf("[security] unban target firewall sync failed: %v", err)
			}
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

	if !nativeSync && removed.Namespace == "panel" {
		return nil
	}
	if err := m.SyncFirewallNow(); err != nil && !errors.Is(err, firewall.ErrElevationRequired) {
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

	if err := m.SyncFirewallNow(); err != nil && !errors.Is(err, firewall.ErrElevationRequired) {
		return count, err
	}
	return count, nil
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

// SyncFirewallNow reconciles all active firewall-enabled bans into Windows Defender Firewall via COM.
func (m *Manager) SyncFirewallNow() error {
	now := m.now()
	bans := m.store.ListSecurityBans()
	active := make([]config.SecurityBan, 0, len(bans))
	for _, b := range bans {
		if isBanActive(b, now) && b.FirewallOn {
			active = append(active, b)
		}
	}
	specs := BuildFirewallSpecs(active, m.rdpPort())
	return m.fw.SyncRules(specs)
}

// EnableFirewallProfiles enables the requested Windows Firewall profile(s) via COM
// and immediately reconciles all active Fail2Ban block rules.
func (m *Manager) EnableFirewallProfiles(profiles []string) ([]string, FirewallStatus, error) {
	enabled, err := m.fw.EnableProfiles(profiles)
	if err != nil {
		return nil, m.fw.Status(), err
	}
	if syncErr := m.SyncFirewallNow(); syncErr != nil {
		log.Printf("[security] sync firewall after enabling profiles failed: %v", syncErr)
	}
	return enabled, m.fw.Status(), nil
}

func (m *Manager) PanelPort() int {
	if m.ports != nil {
		if p := m.ports.PanelPort(); p > 0 {
			return p
		}
	}
	return m.store.GetConfig().Port
}

func (m *Manager) RDPPort() int {
	return m.rdpPort()
}

// BuildFirewallSpecs aggregates active bans into deterministic, chunked Windows Firewall rule specs.
// Every rule stays within the MoServerPanel group with "[MSP] Fail2Ban ..." display prefix
// and packs up to firewallChunkLimit (200) targets per rule to keep firewall lookups fast.
func BuildFirewallSpecs(bans []config.SecurityBan, rdpPort int) []FirewallRuleSpec {
	allSet := make(map[string]struct{})
	portMap := make(map[int]map[string]struct{})
	udpPorts := make(map[int]bool)

	for _, b := range bans {
		if !b.FirewallOn || strings.TrimSpace(b.Target) == "" {
			continue
		}
		if b.BlockScope == "port" && b.TargetPort > 0 {
			if portMap[b.TargetPort] == nil {
				portMap[b.TargetPort] = make(map[string]struct{})
			}
			portMap[b.TargetPort][b.Target] = struct{}{}
			if strings.EqualFold(b.Namespace, "rdp") || (rdpPort > 0 && b.TargetPort == rdpPort) {
				udpPorts[b.TargetPort] = true
			}
		} else {
			allSet[b.Target] = struct{}{}
		}
	}

	// If a target is already in the full-port block set, no need to duplicate it in port-specific rules.
	for port, set := range portMap {
		for target := range set {
			if _, inAll := allSet[target]; inAll {
				delete(set, target)
			}
		}
		if len(set) == 0 {
			delete(portMap, port)
		}
	}

	var specs []FirewallRuleSpec

	// 1. Full-port block chunks
	if len(allSet) > 0 {
		addrs := sortedKeys(allSet)
		for idx, chunk := range chunkStrings(addrs, firewallChunkLimit) {
			specs = append(specs, FirewallRuleSpec{
				Name:            fmt.Sprintf("%s- All #%d", f2bRuleNamePrefix, idx+1),
				Description:     fmt.Sprintf("MSP-F2B 全端口自动封禁规则（共 %d 个目标，由 MoServerPanel 维护）", len(chunk)),
				Protocol:        "Any",
				LocalPort:       "",
				RemoteAddresses: chunk,
			})
		}
	}

	// 2. Port-scoped block chunks (TCP, plus UDP for RDP)
	ports := make([]int, 0, len(portMap))
	for p := range portMap {
		ports = append(ports, p)
	}
	sort.Ints(ports)

	for _, port := range ports {
		addrs := sortedKeys(portMap[port])
		portStr := strconv.Itoa(port)
		for idx, chunk := range chunkStrings(addrs, firewallChunkLimit) {
			specs = append(specs, FirewallRuleSpec{
				Name:            fmt.Sprintf("%s- TCP %d #%d", f2bRuleNamePrefix, port, idx+1),
				Description:     fmt.Sprintf("MSP-F2B 端口 TCP/%d 封禁规则（共 %d 个目标，由 MoServerPanel 维护）", port, len(chunk)),
				Protocol:        "TCP",
				LocalPort:       portStr,
				RemoteAddresses: chunk,
			})
			if udpPorts[port] {
				specs = append(specs, FirewallRuleSpec{
					Name:            fmt.Sprintf("%s- UDP %d #%d", f2bRuleNamePrefix, port, idx+1),
					Description:     fmt.Sprintf("MSP-F2B 端口 UDP/%d 封禁规则（共 %d 个目标，由 MoServerPanel 维护）", port, len(chunk)),
					Protocol:        "UDP",
					LocalPort:       portStr,
					RemoteAddresses: chunk,
				})
			}
		}
	}

	return specs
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
		RDPPort:        m.rdpPort(),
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

// UnbanCLI provides an offline emergency escape hatch (`mo-server-panel.exe unban <ip|all>`)
// that removes matching bans from security_bans.json and reconciles Windows Firewall via COM.
func UnbanCLI(store *config.Store, target string, rdpPort int) (int, error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return 0, errors.New("请指定要解封的 IP/网段，或使用 all 清空全部封禁")
	}

	fw := platformFirewall()
	removed := 0

	if strings.EqualFold(trimmed, "all") {
		if err := store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
			removed = len(list)
			return []config.SecurityBan{}, nil
		}); err != nil {
			return 0, err
		}
		if CanSyncSecurityFirewall() {
			if err := fw.SyncRules(nil); err != nil {
				return removed, fmt.Errorf("持久化封禁已清空，但清理 Windows 防火墙规则失败: %w", err)
			}
		}
		return removed, nil
	}

	canonical, _, err := NormalizeTarget(trimmed)
	if err != nil {
		return 0, err
	}
	if err := store.SaveSecurityBans(func(list []config.SecurityBan) ([]config.SecurityBan, error) {
		out := make([]config.SecurityBan, 0, len(list))
		for _, b := range list {
			if strings.EqualFold(b.Target, canonical) || TargetsOverlap(b.Target, canonical) {
				removed++
				continue
			}
			out = append(out, b)
		}
		return out, nil
	}); err != nil {
		return 0, err
	}

	if CanSyncSecurityFirewall() {
		now := time.Now()
		var active []config.SecurityBan
		for _, b := range store.ListSecurityBans() {
			if isBanActive(b, now) && b.FirewallOn {
				active = append(active, b)
			}
		}
		if err := fw.SyncRules(BuildFirewallSpecs(active, rdpPort)); err != nil {
			return removed, fmt.Errorf("已从记录中移除 %s，但同步 Windows 防火墙失败: %w", canonical, err)
		}
	}
	return removed, nil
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

func (m *Manager) rdpPort() int {
	if m.ports != nil {
		if p := m.ports.RDPPort(); p > 0 {
			return p
		}
	}
	return 3389
}

func isBanActive(b config.SecurityBan, now time.Time) bool {
	if b.Permanent || b.ExpiresAt == nil {
		return true
	}
	return now.Before(*b.ExpiresAt)
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func chunkStrings(items []string, size int) [][]string {
	if size <= 0 || len(items) == 0 {
		return nil
	}
	var chunks [][]string
	for i := 0; i < len(items); i += size {
		end := i + size
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[i:end])
	}
	return chunks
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
