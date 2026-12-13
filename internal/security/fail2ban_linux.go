package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/native"
)

const panelJail = "mo-server-panel"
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

type JailPolicy struct {
	SSH     bool   `json:"ssh,omitempty"`
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Find    int    `json:"find"`
	Retry   int    `json:"retry"`
	Ban     int    `json:"ban"` // 0 means permanent in the panel.
	Ignore  string `json:"ignore"`
}

type JailStatus struct {
	Name      string   `json:"name"`
	BannedIPs []string `json:"bannedIps"`
}

type Fail2BanStatus struct {
	Installed bool         `json:"installed"`
	Active    bool         `json:"active"`
	Managed   bool         `json:"managed"`
	Jails     []string     `json:"jails"`
	JailItems []JailStatus `json:"jailItems"`
	Policy    JailPolicy   `json:"policy"`
	SSHPolicy JailPolicy   `json:"sshPolicy"`
	Error     string       `json:"error,omitempty"`
}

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
	for index, name := range status.Jails {
		if index >= 32 {
			status.Error = "最多展示前 32 个 jail 的详情"
			break
		}
		output, err := client(ctx, "status", name)
		if err != nil {
			status.Error = err.Error()
			continue
		}
		status.JailItems = append(status.JailItems, JailStatus{Name: name, BannedIPs: parseFail2BanIPs(output)})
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
	p := JailPolicy{SSH: true, Enabled: active, Port: 22, Find: 600, Retry: 5, Ban: 0}
	if out, err := native.Command(ctx, "sshd", "-T").Output(); err == nil {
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
		for _, word := range strings.Fields(text) {
			if word == "127.0.0.0/8" || word == "::1" {
				continue
			}
			if value, _, err := NormalizeTarget(word); err == nil {
				ips = append(ips, value)
			}
		}
		p.Ignore = strings.Join(ips, " ")
	}
	return p
}

func ConfigureJail(ctx context.Context, policy JailPolicy) error {
	lock, err := native.Lock(jailLock, 0)
	if err != nil {
		return err
	}
	defer lock.Close()
	return applyPolicy(ctx, policy)
}

func UnbanLinuxFail2BanIP(ctx context.Context, jail, address string) error {
	addr, err := netip.ParseAddr(address)
	if err != nil || addr.Zone() != "" {
		return errors.New("需要单个 IP 地址")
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
	if !slices.Contains(parseJails(summary), jail) {
		return errors.New("防护规则不存在")
	}
	result, err := client(ctx, "set", jail, "unbanip", addr.Unmap().String())
	if err != nil {
		return err
	}
	if result != "1" {
		return errors.New("地址未被该 jail 封禁，请刷新")
	}
	return nil
}

func client(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("fail2ban-client")
	if err != nil {
		return "", errors.New("未安装 fail2ban")
	}
	out, err := native.Command(ctx, path, args...).Output()
	if err != nil {
		return "", fmt.Errorf("fail2ban 操作失败，请检查服务状态和配置: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

var jailName = regexp.MustCompile(`^[[:alnum:]_][[:alnum:]_.-]{0,99}$`)

func parseJails(output string) []string {
	names := []string{}
	for _, line := range strings.Split(output, "\n") {
		if _, list, found := strings.Cut(line, "Jail list:"); found {
			for _, value := range strings.Split(list, ",") {
				name := strings.TrimSpace(value)
				if jailName.MatchString(name) {
					names = append(names, name)
				}
			}
		}
	}
	return names
}

func parseFail2BanIPs(output string) []string {
	addresses := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if _, list, found := strings.Cut(line, "Banned IP list:"); found {
			for _, raw := range strings.Fields(list) {
				if ip, err := netip.ParseAddr(raw); err == nil {
					key := ip.Unmap().String()
					if !seen[key] {
						addresses = append(addresses, key)
						seen[key] = true
					}
				}
			}
		}
	}
	sort.Strings(addresses)
	return addresses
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
	var ignore []string
	for _, raw := range strings.Fields(strings.ReplaceAll(policy.Ignore, ",", " ")) {
		value, _, err := NormalizeTarget(raw)
		if err != nil {
			return "", err
		}
		ignore = append(ignore, value)
	}
	policy.Ignore = strings.Join(ignore, " ")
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
