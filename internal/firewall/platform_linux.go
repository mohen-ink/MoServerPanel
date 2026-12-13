package firewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/native"
)

type LinuxBackendInfo struct {
	Name     string
	Active   bool
	Writable bool
}

const allowIPBlock = true

var probe struct {
	sync.Mutex
	time time.Time
	info LinuxBackendInfo
}

func DetectLinuxBackend() LinuxBackendInfo {
	probe.Lock()
	defer probe.Unlock()
	if time.Since(probe.time) > 15*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		info, _ := detect(ctx)
		probe.info, probe.time = info, time.Now()
	}
	return probe.info
}

func CanManageSystemFirewall() bool {
	return os.Geteuid() == 0 && DetectLinuxBackend().Writable
}

func platformPorts() ([]ListeningPort, error) { return scanPorts() }

func tool(ctx context.Context, name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	output, err := native.Command(ctx, path, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %s: %w", name, strings.TrimSpace(string(output)), err)
	}
	return strings.TrimSpace(string(output)), nil
}

func detect(ctx context.Context) (LinuxBackendInfo, error) {
	var info LinuxBackendInfo
	if _, err := exec.LookPath("ufw"); err == nil {
		result, err := tool(ctx, "ufw", "status")
		if err != nil {
			return info, err
		}
		if strings.HasPrefix(result, "Status: active") {
			info = LinuxBackendInfo{"ufw", true, true}
		} else if !strings.HasPrefix(result, "Status: inactive") {
			return info, errors.New("无法确定 UFW 状态")
		}
	}
	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		state, err := tool(ctx, "firewall-cmd", "--state")
		if err == nil && state == "running" {
			if info.Active {
				return LinuxBackendInfo{}, errors.New("UFW 和 firewalld 同时运行，拒绝混用")
			}
			return LinuxBackendInfo{"firewalld", true, true}, nil
		}
		if err != nil && !strings.Contains(err.Error(), "not running") {
			return LinuxBackendInfo{}, err
		}
	}
	if info.Active {
		return info, nil
	}
	if _, err := exec.LookPath("iptables"); err == nil {
		rules, err := tool(ctx, "iptables", "-S", "INPUT")
		if err != nil {
			return info, err
		}
		if strings.Contains(rules, "-A INPUT ") || strings.Contains(rules, "-P INPUT DROP") {
			return LinuxBackendInfo{"iptables", true, true}, nil
		}
		if v6, e := tool(ctx, "ip6tables", "-S", "INPUT"); e == nil && (strings.Contains(v6, "-A INPUT ") || strings.Contains(v6, "-P INPUT DROP")) {
			return LinuxBackendInfo{"iptables", true, true}, nil
		}
		info = LinuxBackendInfo{"iptables", false, true}
	}
	if _, err := exec.LookPath("nft"); err == nil {
		tables, err := tool(ctx, "nft", "list", "tables")
		if err != nil {
			return LinuxBackendInfo{}, err
		}
		return LinuxBackendInfo{"nftables", tables != "", true}, nil
	}
	return info, nil
}

type change struct {
	Old, Next *config.FirewallRule
}

const firewallLock = "/run/mo-server-panel-firewall.lock"

func (m *Manager) replaceRule(ctx context.Context, old, next *config.FirewallRule) error {
	lock, err := native.Lock(firewallLock, 0)
	if err != nil {
		return err
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	info, err := detect(ctx)
	if err != nil {
		return err
	}
	if !info.Writable {
		return ErrElevationRequired
	}
	if next != nil && next.Backend == "" {
		next.Backend = info.Name
	}
	for _, rule := range []*config.FirewallRule{old, next} {
		if rule != nil {
			if err := validateBackend(rule, info.Name); err != nil {
				return err
			}
		}
	}
	if info.Name == "nftables" {
		return replaceNFT(ctx, change{Old: old, Next: next})
	}
	if old != nil && old.Enabled {
		if err := modify(ctx, *old, false); err != nil {
			return err
		}
	}
	if next != nil && next.Enabled {
		if err := modify(ctx, *next, true); err != nil {
			if old != nil && old.Enabled {
				return errors.Join(err, modify(ctx, *old, true))
			}
			return err
		}
	}
	return nil
}

func (m *Manager) RestoreManagedRules(ctx context.Context) error {
	var failures []error
	for _, rule := range m.ListManagedRules() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !rule.Enabled || rule.Backend == "" {
			continue
		}
		if err := m.replaceRule(ctx, nil, &rule); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func listPlatformSystemRules(ctx context.Context) ([]SystemRule, error) {
	info, err := detect(ctx)
	if err != nil {
		return nil, err
	}
	return systemRules(ctx, info.Name)
}

func validateBackend(rule *config.FirewallRule, backend string) error {
	if rule.Backend != backend {
		return errors.New("规则不属于当前面板防火墙后端")
	}
	if strings.Contains(rule.RemoteAddress, "%") {
		return errors.New("不支持带作用域的来源地址")
	}
	sources, ports := strings.Count(rule.RemoteAddress, ",")+1, strings.Count(rule.Port, ",")+1
	if sources*ports > 32 {
		return errors.New("单条规则最多 32 组地址和端口组合")
	}
	if (backend == "ufw" || backend == "firewalld") && (sources > 1 || ports > 1 || rule.Protocol == "Any") {
		return fmt.Errorf("%s 每条仅支持一个来源、一个端口或连续端口段、TCP 或 UDP", backend)
	}
	return nil
}

func systemRules(ctx context.Context, backend string) ([]SystemRule, error) {
	var output string
	var err error
	switch backend {
	case "ufw":
		output, err = tool(ctx, "ufw", "status", "numbered")
	case "firewalld":
		output, err = tool(ctx, "firewall-cmd", "--list-rich-rules")
	case "iptables":
		return listIPTablesInput(ctx)
	case "nftables":
		output, err = nftSnapshot(ctx)
	default:
		return nil, errors.New("不支持的防火墙后端")
	}
	if err != nil {
		return nil, err
	}
	items := []SystemRule{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || backend == "ufw" && !strings.HasPrefix(line, "[") || backend == "nftables" && !strings.Contains(line, "comment \"MSP-") {
			continue
		}
		item := SystemRule{Name: line, DisplayName: line, Profile: backend, Enabled: true, Managed: strings.Contains(line, "MSP-"), Action: "—"}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "accept") || strings.Contains(lower, "allow") {
			item.Action = "Allow"
		} else if strings.Contains(lower, "drop") || strings.Contains(lower, "deny") || strings.Contains(lower, "reject") {
			item.Action = "Block"
		}
		items = append(items, item)
	}
	return items, nil
}

const nftTable = "inet mo_server_panel"
const nftOwner = "MoServerPanel:v1"

func nftSnapshot(ctx context.Context) (string, error) {
	tables, err := tool(ctx, "nft", "list", "tables")
	if err != nil {
		return "", err
	}
	if !strings.Contains("\n"+tables+"\n", "\ntable "+nftTable+"\n") {
		return "", nil
	}
	output, err := tool(ctx, "nft", "-a", "list", "table", "inet", "mo_server_panel")
	if err != nil {
		return "", err
	}
	if !strings.Contains(output, `comment "`+nftOwner+`"`) || !strings.Contains(output, "chain input {") || strings.Count(output, "chain ") != 1 {
		return "", errors.New("同名 nftables 表不属于面板")
	}
	return output, nil
}

func nftBatch(op change, snapshot string) (string, error) {
	rule := op.Next
	if rule == nil {
		rule = op.Old
	}
	var batch strings.Builder
	if snapshot == "" {
		if op.Next == nil || !op.Next.Enabled {
			return "", nil
		}
		fmt.Fprintf(&batch, "create table %s { comment \"%s\"; }\nadd chain %s input { type filter hook input priority -10; policy accept; }\n", nftTable, nftOwner, nftTable)
	}
	for _, line := range strings.Split(snapshot, "\n") {
		if !strings.Contains(line, `comment "`+rule.WinRuleName+`"`) {
			continue
		}
		_, handle, ok := strings.Cut(line, "# handle ")
		number, err := strconv.ParseUint(strings.TrimSpace(handle), 10, 64)
		if !ok || err != nil {
			return "", errors.New("无法识别 nftables 规则句柄")
		}
		fmt.Fprintf(&batch, "delete rule %s input handle %d\n", nftTable, number)
	}
	if op.Next != nil && rule.Enabled {
		verb, verdict := "add", "accept"
		if rule.Action == "Block" {
			verb, verdict = "insert", "drop"
		}
		for _, source := range strings.Split(rule.RemoteAddress, ",") {
			condition := ""
			if source != "Any" {
				family := "ip"
				if strings.Contains(source, ":") {
					family = "ip6"
				}
				if prefix, err := netip.ParsePrefix(source); err == nil {
					source = prefix.Masked().String()
				}
				condition = family + " saddr " + source + " "
			}
			if rule.Protocol == "IP" {
				fmt.Fprintf(&batch, "insert rule %s input %sdrop comment %q\n", nftTable, condition, rule.WinRuleName)
				continue
			}
			for _, proto := range protocols(rule.Protocol) {
				for _, port := range strings.Split(rule.Port, ",") {
					fmt.Fprintf(&batch, "%s rule %s input %s%s dport %s %s comment %q\n", verb, nftTable, condition, proto, port, verdict, rule.WinRuleName)
				}
			}
		}
	}
	return batch.String(), nil
}

func protocols(proto string) []string {
	if proto == "Any" {
		return []string{"tcp", "udp"}
	}
	return []string{strings.ToLower(proto)}
}

func replaceNFT(ctx context.Context, op change) error {
	snapshot, err := nftSnapshot(ctx)
	if err != nil {
		return err
	}
	batch, err := nftBatch(op, snapshot)
	if err != nil || batch == "" {
		return err
	}
	path, err := exec.LookPath("nft")
	if err != nil {
		return err
	}
	cmd := native.Command(ctx, path, "-f", "-")
	cmd.Stdin = strings.NewReader(batch)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nftables 事务失败: %s: %w", output, err)
	}
	return nil
}
