package firewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/native"
	"golang.org/x/sys/unix"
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
		var info LinuxBackendInfo
		if err := native.Call(ctx, "firewall-info", nil, &info, Control); err != nil {
			info = LinuxBackendInfo{}
		}
		probe.info, probe.time = info, time.Now()
	}
	return probe.info
}

func CanManageSystemFirewall() bool { return DetectLinuxBackend().Writable }

func platformPorts() ([]ListeningPort, error) {
	var ports []ListeningPort
	if err := native.Call(context.Background(), "firewall-ports", nil, &ports, Control); err != nil {
		return scanPorts()
	}
	return ports, nil
}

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
	Backend   string
	Old, Next *config.FirewallRule
}

func (m *Manager) replaceRule(ctx context.Context, old, next *config.FirewallRule) error {
	backend := DetectLinuxBackend().Name
	if next != nil && next.Backend == "" {
		next.Backend = backend
	}
	return native.Call(context.WithoutCancel(ctx), "firewall-change", change{backend, old, next}, nil, Control)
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
	items := []SystemRule{}
	err := native.Call(ctx, "firewall-list", nil, &items, Control)
	return items, err
}

var ruleID = regexp.MustCompile(`^[a-f0-9]{12}$`)

func validateRule(rule *config.FirewallRule, backend string) error {
	if rule.Backend != backend || !ruleID.MatchString(rule.ID) || rule.WinRuleName != RulePrefix+rule.ID {
		return errors.New("规则不属于当前面板防火墙后端")
	}
	if rule.Protocol == "IP" {
		return validateIPBlock(rule.RemoteAddress, rule.Action, rule.Port)
	}
	port, err := ValidatePortSpec(rule.Port)
	if err != nil || port != rule.Port {
		return errors.New("端口格式错误")
	}
	proto, err := ValidateProtocol(rule.Protocol)
	if err != nil || proto != rule.Protocol {
		return errors.New("协议错误")
	}
	action, err := ValidateAction(rule.Action)
	if err != nil || action != rule.Action {
		return errors.New("动作错误")
	}
	addr, err := ValidateRemoteAddress(rule.RemoteAddress)
	if err != nil || addr != rule.RemoteAddress || strings.Contains(addr, "%") {
		return errors.New("来源地址错误")
	}
	if (strings.Count(addr, ",")+1)*(strings.Count(port, ",")+1) > 32 {
		return errors.New("单条规则最多 32 组地址和端口组合")
	}
	if backend == "ufw" && (strings.Contains(addr, ",") || strings.Contains(port, ",") || proto == "Any") {
		return errors.New("UFW 每条仅支持一个来源、一个端口或连续端口段、TCP 或 UDP")
	}
	if backend == "firewalld" && (strings.Contains(addr, ",") || strings.Contains(port, ",") || proto == "Any") {
		return errors.New("firewalld 请分条配置协议、来源和端口段")
	}
	return nil
}

func Control(ctx context.Context, req native.Request) (any, error) {
	if req.Action == "firewall-ports" {
		return scanPorts()
	}
	lock, err := os.OpenFile("/run/mo-server-panel-firewall.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return nil, err
	}
	info, err := detect(ctx)
	if err != nil {
		return nil, err
	}
	if req.Action == "firewall-info" {
		return info, nil
	}
	if !info.Writable {
		return nil, ErrElevationRequired
	}
	if req.Action == "firewall-list" {
		return systemRules(ctx, info.Name)
	}
	if req.Action == "firewall-system" && info.Name == "iptables" {
		var op SystemChange
		if err := json.Unmarshal(req.Payload, &op); err != nil {
			return nil, err
		}
		return nil, changeIPTablesInput(ctx, op)
	}
	var op change
	if req.Action != "firewall-change" || json.Unmarshal(req.Payload, &op) != nil || op.Backend != info.Name || (op.Old == nil && op.Next == nil) {
		return nil, errors.New("防火墙后端已变化或请求无效，请刷新")
	}
	if op.Old != nil && op.Next != nil && op.Old.ID != op.Next.ID {
		return nil, errors.New("禁止改变规则 ID")
	}
	for _, rule := range []*config.FirewallRule{op.Old, op.Next} {
		if rule != nil {
			if err := validateRule(rule, info.Name); err != nil {
				return nil, err
			}
		}
	}
	if info.Name == "nftables" {
		return nil, replaceNFT(ctx, op)
	}
	if op.Old != nil && op.Old.Enabled {
		if err := modify(ctx, *op.Old, false); err != nil {
			return nil, err
		}
	}
	if op.Next != nil && op.Next.Enabled {
		if err := modify(ctx, *op.Next, true); err != nil {
			if op.Old != nil && op.Old.Enabled {
				return nil, errors.Join(err, modify(ctx, *op.Old, true))
			}
			return nil, err
		}
	}
	return nil, nil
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
