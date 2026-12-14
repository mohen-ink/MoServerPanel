package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/native"
)

const (
	f2bStatusCacheTTL = 5 * time.Second
	sshPolicyCacheTTL = 60 * time.Second
)

var (
	f2bCacheMu       sync.Mutex
	f2bCachedAt      time.Time
	f2bCachedStatus  Fail2BanStatus
	f2bInFlight      chan struct{}
	sshPolicyCacheMu sync.Mutex
	sshPolicyAt      time.Time
	sshPolicyCached  JailPolicy
	sshPolicyValid   bool
)

func InvalidateLinuxFail2BanCache() {
	f2bCacheMu.Lock()
	f2bCachedAt = time.Time{}
	f2bCacheMu.Unlock()
	sshPolicyCacheMu.Lock()
	sshPolicyValid = false
	sshPolicyCacheMu.Unlock()
}

// LinuxFail2BanStatusCached deduplicates concurrent status reads and reuses
// snapshots for 5 seconds so status/bans/events don't rerun fail2ban-client.
func LinuxFail2BanStatusCached(ctx context.Context) Fail2BanStatus {
	for {
		f2bCacheMu.Lock()
		if !f2bCachedAt.IsZero() && time.Since(f2bCachedAt) < f2bStatusCacheTTL {
			snap := f2bCachedStatus
			f2bCacheMu.Unlock()
			return snap
		}
		if f2bInFlight != nil {
			wait := f2bInFlight
			f2bCacheMu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return Fail2BanStatus{Jails: []string{}, JailItems: []JailStatus{}, Error: ctx.Err().Error()}
			}
		}
		wait := make(chan struct{})
		f2bInFlight = wait
		f2bCacheMu.Unlock()

		snap := LinuxFail2BanStatus(ctx)

		f2bCacheMu.Lock()
		if snap.Error == "" {
			f2bCachedStatus = snap
			f2bCachedAt = time.Now()
		}
		f2bInFlight = nil
		close(wait)
		f2bCacheMu.Unlock()
		return snap
	}
}

const jailFile = "/etc/fail2ban/jail.d/mo-server-panel.local"
const sshFile = "/etc/fail2ban/jail.d/zz-mo-server-panel-sshd.local"
const filterFile = "/etc/fail2ban/filter.d/mo-server-panel.conf"
const jailLock = "/run/mo-server-panel-jail.lock"
const marker = "# Managed by MoServerPanel"
const owner = marker + " v1\n"
const filterData = owner + `[Definition]
failregex = ^\s*(?:\S+\s+)*\[auth\] panel login failure remote_ip=<HOST>\s*$
ignoreregex =
journalmatch = _SYSTEMD_UNIT=mo-server-panel.service
`

func LinuxFail2BanStatus(ctx context.Context) Fail2BanStatus {
	status := Fail2BanStatus{Jails: []string{}, JailItems: []JailStatus{}}
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		return status
	}
	status.Installed = true
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	defer lock.Close()
	summary, err := client(ctx, "status")
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Active = true
	status.Jails = parseJails(summary)
	policy, owned := managedPolicy(jailFile)
	status.Managed = owned && slices.Contains(status.Jails, panelJail)
	policy.Enabled = status.Managed
	status.Policy = policy
	sshActive := slices.Contains(status.Jails, "sshd")
	ssh, _ := managedPolicy(sshFile)
	if ssh.Port == 0 {
		ssh = currentSSHPolicy(ctx, sshActive)
	}
	ssh.Enabled = sshActive
	status.SSHPolicy = ssh
	for _, name := range status.Jails {
		output, err := client(ctx, "status", name)
		if err != nil {
			status.Error = err.Error()
			continue
		}
		item := parseJailStatus(name, output)
		if len(item.BannedIPs) > 0 {
			times, err := client(ctx, "get", name, "banip", "--with-time")
			permanent := false
			switch {
			case name == "sshd":
				permanent = ssh.Ban == 0
			case name == panelJail && owned:
				permanent = policy.Ban == 0
			case err != nil || times == "":
				duration, _ := client(ctx, "get", name, "bantime")
				permanent = duration == "-1" || duration == "0"
			}
			item.Bans = parseBanRecords(item.BannedIPs, times, time.Local, permanent)
			for _, b := range item.Bans {
				if b.Permanent {
					item.PermanentBanned++
				}
			}
		}
		status.JailItems = append(status.JailItems, item)
	}
	return status
}

func HasPanelJail(ctx context.Context) bool {
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return false
	}
	defer lock.Close()
	if _, owned := managedPolicy(jailFile); !owned {
		return false
	}
	summary, err := client(ctx, "status")
	return err == nil && slices.Contains(parseJails(summary), panelJail)
}

func (p JailPolicy) fail2banTime() int {
	if p.Ban == 0 {
		return -1
	}
	return p.Ban
}

func currentSSHPolicy(ctx context.Context, active bool) JailPolicy {
	sshPolicyCacheMu.Lock()
	if sshPolicyValid && time.Since(sshPolicyAt) < sshPolicyCacheTTL && sshPolicyCached.Enabled == active {
		cached := sshPolicyCached
		sshPolicyCacheMu.Unlock()
		return cached
	}
	sshPolicyCacheMu.Unlock()

	p := JailPolicy{SSH: true, Enabled: active, Port: 22, Find: 600, Retry: 5, Ban: 0}
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if out, err := native.Command(probe, "sshd", "-T").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if raw, ok := strings.CutPrefix(line, "port "); ok {
				if port, err := strconv.Atoi(raw); err == nil && port > 0 && port <= 65535 {
					p.Port = port
					break
				}
			}
		}
	}
	if !active {
		return p
	}
	for key, dest := range map[string]*int{"findtime": &p.Find, "maxretry": &p.Retry, "bantime": &p.Ban} {
		if value, err := client(ctx, "get", "sshd", key); err == nil {
			if n, err := strconv.Atoi(value); err == nil {
				if key == "bantime" && n == -1 {
					n = 0
				}
				*dest = n
			}
		}
	}
	if text, err := client(ctx, "get", "sshd", "ignoreip"); err == nil {
		var ips []string
		for word := range strings.FieldsSeq(strings.ReplaceAll(text, ",", " ")) {
			if word == "127.0.0.0/8" || word == "::1" {
				continue
			}
			if value, _, err := NormalizeTarget(word); err == nil {
				ips = append(ips, value)
			}
		}
		p.Ignore = strings.Join(ips, " ")
	}
	sshPolicyCacheMu.Lock()
	sshPolicyCached = p
	sshPolicyAt = time.Now()
	sshPolicyValid = true
	sshPolicyCacheMu.Unlock()
	return p
}

func ConfigureJail(ctx context.Context, policy JailPolicy) error {
	defer InvalidateLinuxFail2BanCache()
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return err
	}
	defer lock.Close()
	return applyPolicy(ctx, policy)
}

func BanLinuxFail2BanIP(ctx context.Context, jail, address string) error {
	return setFail2BanIP(ctx, jail, address, true)
}

func UnbanLinuxFail2BanIP(ctx context.Context, jail, address string) error {
	return setFail2BanIP(ctx, jail, address, false)
}

func setFail2BanIP(ctx context.Context, jail, address string, ban bool) error {
	defer InvalidateLinuxFail2BanCache()
	addr, err := netip.ParseAddr(address)
	if err != nil || addr.Zone() != "" {
		return errors.New("需要单个 IP 地址")
	}
	if ban && IsLoopbackOrUnspecified(addr) {
		return errors.New("禁止封禁回环或未指定地址")
	}
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return err
	}
	defer lock.Close()
	summary, err := client(ctx, "status")
	if err != nil {
		return err
	}
	jails := parseJails(summary)
	ip := addr.Unmap().String()
	if ban {
		jail, err = banJail(jails, jail)
		if err != nil {
			return err
		}
		_, err = client(ctx, "set", jail, "banip", ip)
		return err
	}
	if !slices.Contains(jails, jail) {
		return errors.New("防护规则不存在")
	}
	result, err := client(ctx, "set", jail, "unbanip", ip)
	if err != nil {
		return err
	}
	if result != "1" {
		return errors.New("地址未被该 jail 封禁，请刷新")
	}
	return nil
}

func UnbanAllLinuxFail2Ban(ctx context.Context, jail string) (int, error) {
	defer InvalidateLinuxFail2BanCache()
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	summary, err := client(ctx, "status")
	if err != nil {
		return 0, err
	}
	jails := parseJails(summary)
	args := []string{"unban", "--all"}
	if jail != "" {
		if !slices.Contains(jails, jail) {
			return 0, errors.New("防护规则不存在")
		}
		jails = []string{jail}
		args = []string{"set", jail, "unbanip", "--all"}
	}
	var snapshot []JailStatus
	count := 0
	for _, name := range jails {
		output, err := client(ctx, "status", name)
		if err != nil {
			return 0, err
		}
		item := parseJailStatus(name, output)
		snapshot = append(snapshot, item)
		count += item.CurrentlyBanned
	}
	// Older clients may treat --all as an address and report zero removals.
	result, bulkErr := client(ctx, args...)
	if bulkErr == nil && (result != "0" || count == 0) {
		return count, nil
	}
	removed := 0
	for _, item := range snapshot {
		if len(item.BannedIPs) < item.CurrentlyBanned {
			return removed, fmt.Errorf("%s 未返回完整的封禁 IP 列表，无法逐个解封", item.Name)
		}
		for _, ip := range item.BannedIPs {
			result, err := client(ctx, "set", item.Name, "unbanip", ip)
			if err != nil {
				return removed, err
			}
			if result == "1" {
				removed++
			}
		}
	}
	return removed, nil
}

func UpdateLinuxFail2BanWhitelist(ctx context.Context, target string, add bool) (int, error) {
	defer InvalidateLinuxFail2BanCache()
	target, cidr, err := NormalizeTarget(target)
	if err != nil {
		return 0, err
	}
	if TargetsOverlap(target, "127.0.0.0/8") || TargetContainsIP(target, netip.IPv6Loopback()) {
		return 0, errors.New("禁止修改本机回环地址的白名单")
	}
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	summary, err := client(ctx, "status")
	if err != nil {
		return 0, err
	}
	jails := parseJails(summary)
	var policies []JailPolicy
	sshActive := slices.Contains(jails, "sshd")
	if ssh, managed := managedPolicy(sshFile); sshActive || managed {
		if ssh.Port == 0 {
			ssh = currentSSHPolicy(ctx, sshActive)
		}
		ssh.SSH = true
		ssh.Enabled = sshActive || ssh.Enabled
		policies = append(policies, ssh)
	}
	panel, managed := managedPolicy(jailFile)
	if (managed && panel.Enabled) || slices.Contains(jails, panelJail) {
		if !managed || panel.Port == 0 {
			return 0, errors.New("无法读取托管的面板防护策略，拒绝覆盖")
		}
		panel.SSH = false
		panel.Enabled = true
		policies = append(policies, panel)
	}
	if len(policies) == 0 {
		return 0, errors.New("请先启用至少一个防护规则")
	}
	for i := range policies {
		policies[i].Ignore, err = updateIgnore(policies[i].Ignore, target, add)
		if err != nil {
			return 0, err
		}
	}
	// applyPolicy rolls back its own jail. Restore SSH too if the panel update fails.
	var previousSSH []byte
	if len(policies) == 2 {
		previousSSH, err = readManagedConfig(sshFile)
		if err != nil {
			return 0, err
		}
	}
	for i, policy := range policies {
		if err := applyPolicy(ctx, policy); err != nil {
			if i == 1 {
				rollback := replaceConfig(sshFile, previousSSH)
				_, reload := client(context.WithoutCancel(ctx), "reload")
				return 0, errors.Join(err, rollback, reload)
			}
			return 0, err
		}
	}
	unbanned := 0
	if add && !cidr {
		for _, name := range jails {
			output, err := client(ctx, "status", name)
			if err != nil || !slices.Contains(parseJailStatus(name, output).BannedIPs, target) {
				continue
			}
			if result, err := client(ctx, "set", name, "unbanip", target); err == nil && result == "1" {
				unbanned++
			}
		}
	}
	return unbanned, nil
}

func LinuxSecurityEvents(ctx context.Context, limit int, bannedIPs map[string]bool, totalFailedFromJails int) LinuxSecurityEventsResponse {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := native.Command(ctx, "journalctl", "--since", "24 hours ago", "-n", "1500", "--no-pager", "--output=short-iso",
		"-u", "ssh", "-u", "sshd", "-u", "fail2ban", "-u", panelJail).Output()
	if err != nil {
		out = nil
	}
	return parseLinuxSecurityEvents(string(out), fail2banLogTail(), time.Now(), limit, bannedIPs, totalFailedFromJails)
}

func fail2banLogTail() string {
	const limit = 256 << 10
	f, err := os.Open("/var/log/fail2ban.log")
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	data, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-limit), limit))
	if err != nil {
		return ""
	}
	return string(data)
}

func client(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("fail2ban-client")
	if err != nil {
		return "", errors.New("未安装 fail2ban")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := native.Command(ctx, path, args...).Output()
	if err != nil {
		return "", fmt.Errorf("fail2ban 操作失败，请检查服务状态和配置: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func readManagedConfig(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	header, _, _ := strings.Cut(string(data), "\n")
	header = strings.TrimSpace(header)
	if header != marker && !strings.HasPrefix(header, marker+" ") {
		return nil, errors.New("存在非托管配置，拒绝覆盖")
	}
	return data, nil
}

func managedPolicy(path string) (JailPolicy, bool) {
	data, err := readManagedConfig(path)
	if err != nil || data == nil {
		return JailPolicy{}, false
	}
	// The header establishes ownership. Metadata is only for the settings form.
	for _, line := range strings.Split(string(data), "\n") {
		if comment, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok {
			var policy JailPolicy
			if json.Unmarshal([]byte(comment), &policy) == nil {
				return policy, true
			}
		}
	}
	return JailPolicy{}, true
}

func renderJail(policy JailPolicy) (string, error) {
	if policy.Port < 1 || policy.Port > 65535 || policy.Find < 10 || policy.Find > 604800 || policy.Retry < 1 || policy.Retry > 1000 || policy.Ban < 0 || policy.Ban > 31536000 || len(policy.Ignore) > 2048 {
		return "", errors.New("请检查端口、统计窗口、失败次数、封禁时间和白名单长度")
	}
	ignore, err := updateIgnore(policy.Ignore, "", false)
	if err != nil {
		return "", err
	}
	policy.Ignore = ignore
	metadata, err := json.Marshal(policy)
	if err != nil {
		return "", err
	}
	name := panelJail
	if policy.SSH {
		name = "sshd"
	}
	return fmt.Sprintf(owner+"# %s\n[%s]\nenabled = %t\nbackend = systemd\nfilter = %s\nport = %d\nprotocol = tcp\nusedns = no\nfindtime = %d\nmaxretry = %d\nbantime = %d\nignoreip = 127.0.0.0/8 ::1 %s\n", metadata, name, policy.Enabled, name, policy.Port, policy.Find, policy.Retry, policy.fail2banTime(), policy.Ignore), nil
}

func replaceConfig(path string, data []byte) error {
	if data == nil {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".msp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func applyPolicy(ctx context.Context, next JailPolicy) error {
	path, target := jailFile, panelJail
	if next.SSH {
		path, target = sshFile, "sshd"
	}
	data, err := renderJail(next)
	if err != nil {
		return err
	}
	previous, err := readManagedConfig(path)
	if err != nil {
		return err
	}
	createdFilter := false
	if !next.SSH {
		if previous == nil {
			summary, err := client(ctx, "status")
			if err != nil {
				return err
			}
			if slices.Contains(parseJails(summary), panelJail) {
				return errors.New("同名 jail 已存在，拒绝接管")
			}
			if !next.Enabled {
				return errors.New("尚未启用面板 jail")
			}
		}
		filter, err := readManagedConfig(filterFile)
		if err != nil {
			return err
		}
		if filter == nil {
			if err := replaceConfig(filterFile, []byte(filterData)); err != nil {
				return err
			}
			createdFilter = true
		}
	}
	if err = replaceConfig(path, []byte(data)); err == nil {
		_, err = client(ctx, "-t")
	}
	if err == nil {
		_, err = client(ctx, "reload")
	}
	if err == nil {
		output, check := client(ctx, "status")
		err = check
		active := slices.Contains(parseJails(output), target)
		if err == nil && active != next.Enabled {
			err = errors.New("fail2ban 未应用防护策略")
		}
	}
	if err == nil && next.Enabled {
		var actual string
		actual, err = client(ctx, "get", target, "bantime")
		if err == nil && actual != strconv.Itoa(next.fail2banTime()) {
			err = errors.New("fail2ban 未应用封禁时长")
		}
	}
	if err == nil {
		return nil
	}
	rollback := replaceConfig(path, previous)
	if createdFilter {
		rollback = errors.Join(rollback, replaceConfig(filterFile, nil))
	}
	_, reload := client(context.WithoutCancel(ctx), "reload")
	return errors.Join(err, rollback, reload)
}
