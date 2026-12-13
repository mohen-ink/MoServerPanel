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
	"golang.org/x/sys/unix"
)

const panelJail = "mo-server-panel"
const jailFile = "/etc/fail2ban/jail.d/mo-server-panel.local"
const sshFile = "/etc/fail2ban/jail.d/zz-mo-server-panel-sshd.local"
const filterFile = "/etc/fail2ban/filter.d/mo-server-panel.conf"
const owner = "# Managed by MoServerPanel v1\n"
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
	if err := native.Call(ctx, "jails", nil, &status, Control); err != nil {
		status.Error = err.Error()
	}
	return status
}

func HasPanelJail(ctx context.Context) bool {
	var managed bool
	return native.Call(ctx, "jail-active", nil, &managed, Control) == nil && managed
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
	return native.Call(ctx, "jail-policy", policy, nil, Control)
}

type unbanRequest struct{ Jail, IP string }

func UnbanLinuxFail2BanIP(ctx context.Context, jail, address string) error {
	return native.Call(ctx, "jail-unban", unbanRequest{jail, address}, nil, Control)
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

func managedPolicy(path string) (JailPolicy, bool) {
	data, err := os.ReadFile(path)
	var policy JailPolicy
	if err != nil || !strings.HasPrefix(string(data), owner+"# ") {
		return policy, false
	}
	metadata, _, _ := strings.Cut(strings.TrimPrefix(string(data), owner+"# "), "\n")
	if json.Unmarshal([]byte(metadata), &policy) != nil {
		return policy, false
	}
	expected, err := renderJail(policy)
	if policy.SSH != (path == sshFile) || err != nil || string(data) != expected {
		return JailPolicy{}, false
	}
	if policy.SSH {
		return policy, true
	}
	filter, filterErr := os.ReadFile(filterFile)
	return policy, filterErr == nil && string(filter) == filterData
}

func Control(ctx context.Context, req native.Request) (any, error) {
	lock, err := os.OpenFile("/run/mo-server-panel-jail.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return nil, err
	}
	summary, err := client(ctx, "status")
	if err != nil {
		return nil, err
	}
	policy, owned := managedPolicy(jailFile)
	ssh, sshOwned := managedPolicy(sshFile)
	status := Fail2BanStatus{Installed: true, Active: true, Jails: parseJails(summary), JailItems: []JailStatus{}, Policy: policy}
	present := slices.Contains(status.Jails, panelJail)
	status.Managed = owned && present && policy.Enabled
	switch req.Action {
	case "jail-active":
		return status.Managed, nil
	case "jails":
		if !sshOwned {
			ssh = currentSSHPolicy(ctx, slices.Contains(status.Jails, "sshd"))
		}
		ssh.Enabled = slices.Contains(status.Jails, "sshd")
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
		return status, nil
	case "jail-unban":
		var value unbanRequest
		if json.Unmarshal(req.Payload, &value) != nil || !jailName.MatchString(value.Jail) || !slices.Contains(status.Jails, value.Jail) {
			return nil, errors.New("防护规则不存在")
		}
		addr, err := netip.ParseAddr(value.IP)
		if err != nil || addr.Zone() != "" {
			return nil, errors.New("需要单个 IP 地址")
		}
		result, err := client(ctx, "set", value.Jail, "unbanip", addr.Unmap().String())
		if err != nil {
			return nil, err
		}
		if result != "1" {
			return nil, errors.New("地址未被该 jail 封禁，请刷新")
		}
		return nil, nil
	case "jail-policy":
		var next JailPolicy
		if json.Unmarshal(req.Payload, &next) != nil {
			return nil, errors.New("策略格式错误")
		}
		if next.SSH {
			return nil, applyPolicy(ctx, next, sshOwned)
		}
		if !owned && present {
			return nil, errors.New("同名 jail 已存在，拒绝接管")
		}
		return nil, applyPolicy(ctx, next, owned)
	}
	return nil, errors.New("未知 fail2ban 操作")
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

func applyPolicy(ctx context.Context, next JailPolicy, owned bool) error {
	path, target := jailFile, panelJail
	if next.SSH {
		path, target = sshFile, "sshd"
	}
	data, err := renderJail(next)
	if err != nil {
		return err
	}
	var previous []byte
	if owned {
		previous, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	} else if next.SSH {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return errors.New("SSH 策略文件已存在")
		}
	} else {
		for _, path := range []string{filterFile, jailFile} {
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				return errors.New("存在非托管配置，拒绝覆盖")
			}
		}
		if !next.Enabled {
			return errors.New("尚未启用面板 jail")
		}
		if err := replaceConfig(filterFile, []byte(filterData)); err != nil {
			return err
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
	if !owned && !next.SSH {
		rollback = errors.Join(rollback, replaceConfig(filterFile, nil))
	}
	_, reload := client(ctx, "reload")
	return errors.Join(err, rollback, reload)
}
