//go:build windows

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

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const firewallChunkLimit = 200
const syncAutoBans = true

type platformState struct {
	fw FirewallBackend
	// Cross-source 1-to-1 dedup queues for RDP (Security 4625 <-> RdpCoreTS 140)
	pending4625 map[string][]time.Time
	pending140  map[string][]time.Time

	syncCh  chan struct{}
	monMu   sync.RWMutex
	monStat MonitorStatus
}

func newPlatformState() platformState {
	return platformState{
		fw:          NewCOMFirewallBackend(),
		pending4625: make(map[string][]time.Time),
		pending140:  make(map[string][]time.Time),
		syncCh:      make(chan struct{}, 1),
	}
}

func NewManagerWithFirewall(store *config.Store, fw FirewallBackend, ports PortResolver) *Manager {
	m := NewManager(store, ports)
	m.fw = fw
	return m
}

func CanSyncSecurityFirewall() bool { return sysinfo.IsElevated() }

func (m *Manager) startPlatform(ctx context.Context) {
	if CanSyncSecurityFirewall() {
		if err := m.SyncFirewallNow(); err != nil {
			log.Printf("[security] startup firewall sync warning: %v", err)
		}
	}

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
	select {
	case m.syncCh <- struct{}{}:
	default:
	}
}

// SyncFirewallNow reconciles all active firewall-enabled bans into Windows Defender Firewall via COM.
func (m *Manager) SyncFirewallNow() error {
	return m.fw.SyncRules(activeFirewallSpecs(m.store.ListSecurityBans(), m.now(), m.RDPPort()))
}

func activeFirewallSpecs(bans []config.SecurityBan, now time.Time, rdpPort int) []FirewallRuleSpec {
	active := make([]config.SecurityBan, 0, len(bans))
	for _, b := range bans {
		if isBanActive(b, now) && b.FirewallOn {
			active = append(active, b)
		}
	}
	return BuildFirewallSpecs(active, rdpPort)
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

func (m *Manager) syncFirewallAfterUnban() error {
	err := m.SyncFirewallNow()
	if errors.Is(err, firewall.ErrElevationRequired) {
		return nil
	}
	return err
}

func syncFirewallAfterUnbanCLI(store *config.Store, rdpPort int) error {
	if !CanSyncSecurityFirewall() {
		return nil
	}
	specs := activeFirewallSpecs(store.ListSecurityBans(), time.Now(), rdpPort)
	if err := NewCOMFirewallBackend().SyncRules(specs); err != nil {
		return fmt.Errorf("已更新封禁记录，但同步 Windows 防火墙失败: %w", err)
	}
	return nil
}

func (m *Manager) RDPPort() int {
	if m.ports != nil {
		if p := m.ports.RDPPort(); p > 0 {
			return p
		}
	}
	return 3389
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
