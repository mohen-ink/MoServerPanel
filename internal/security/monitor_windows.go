//go:build windows

package security

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

const crossSourceDedup = 2500 * time.Millisecond

type MonitorStatus struct {
	SecurityChannelActive  bool   `json:"securityChannelActive"`
	SecurityChannelError   string `json:"securityChannelError,omitempty"`
	RdpCoreTSChannelActive bool   `json:"rdpCoreTsChannelActive"`
	RdpCoreTSChannelError  string `json:"rdpCoreTsChannelError,omitempty"`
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
