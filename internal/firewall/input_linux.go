package firewall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/native"
)

type SystemChange struct {
	ID   string
	Next *RuleInput
}

func ChangeSystemRule(ctx context.Context, op SystemChange) error {
	lock, err := native.Lock(firewallLock, 0)
	if err != nil {
		return err
	}
	defer lock.Close()
	info, err := detect(ctx)
	if err != nil {
		return err
	}
	if info.Name != "iptables" {
		return errors.New("当前防火墙后端不是 iptables，请刷新")
	}
	return changeIPTablesInput(ctx, op)
}

// Match complete INPUT statements only. Extra matches, jumps and policies are
// displayed verbatim and never reconstructed from partial data.
var inputPort = regexp.MustCompile(`^-A INPUT(?: -s ([0-9a-fA-F.:/]+))? -p (tcp|udp)(?: -m (tcp|udp))? --dport ([0-9]+(?::[0-9]+)?)(?: -m comment --comment (?:"([^"\\]*)"|([^"\\ ]+)))?(?: -j (ACCEPT|DROP))?$`)
var managedComment = regexp.MustCompile(` --comment "?MSP-[a-f0-9]{12}"?(?: |$)`)

const disabledPrefix = "MSP-disabled:"

func parseInputRule(line, family string) (SystemRule, bool) {
	item := SystemRule{Name: line, DisplayName: line, Profile: "iptables", Family: family, Enabled: true, Action: "—", Managed: managedComment.MatchString(line)}
	match := inputPort.FindStringSubmatch(line)
	if match == nil || item.Managed || (match[3] != "" && match[3] != match[2]) {
		return item, false
	}
	port, err := ValidatePortSpec(strings.ReplaceAll(match[4], ":", "-"))
	if err != nil {
		return item, false
	}
	source, err := inputSource(match[1], family)
	if err != nil {
		return item, false
	}
	remark, verdict := match[5]+match[6], match[7]
	if verdict == "" {
		raw, ok := strings.CutPrefix(remark, disabledPrefix)
		if !ok {
			return item, false
		}
		verdict, remark, ok = strings.Cut(raw, ":")
		if !ok || (verdict != "DROP" && verdict != "ACCEPT") {
			return item, false
		}
		item.Enabled = false
	}
	item.Protocol = strings.ToUpper(match[2])
	item.LocalPort = port
	item.RemoteAddress = source
	item.Remark = remark
	item.Action = "Allow"
	if verdict == "DROP" {
		item.Action = "Block"
	}
	return item, true
}

func inputSource(raw, family string) (string, error) {
	src, err := ValidateRemoteAddress(raw)
	if err != nil || strings.ContainsAny(raw, ",%") {
		return "", errors.New("请填写单个 IP 或网段")
	}
	if src != "Any" {
		host, _, _ := strings.Cut(src, "/")
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Is4() != (family == "IPv4") {
			return "", fmt.Errorf("来源地址需为 %s", family)
		}
	}
	return src, nil
}

func inputSnapshot(output, family string) []SystemRule {
	generation := sha256.Sum256([]byte(family + "\n" + output))
	result := []SystemRule{}
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "-A INPUT ") {
			continue
		}
		item, editable := parseInputRule(line, family)
		if editable {
			item.EditID = fmt.Sprintf("%s-%x-%d", family, generation[:16], len(result)+1)
		}
		result = append(result, item)
	}
	return result
}

func listIPTablesInput(ctx context.Context) ([]SystemRule, error) {
	v4, err := tool(ctx, "iptables", "-w", "2", "-S", "INPUT")
	if err != nil {
		return nil, err
	}
	rules := inputSnapshot(v4, "IPv4")
	if v6, err := tool(ctx, "ip6tables", "-w", "2", "-S", "INPUT"); err == nil {
		rules = append(rules, inputSnapshot(v6, "IPv6")...)
	}
	return rules, nil
}

func inputArgs(index int, family string, next *RuleInput) ([]string, error) {
	pos := strconv.Itoa(index)
	if next == nil {
		return []string{"-D", "INPUT", pos}, nil
	}
	if next.Protocol != "TCP" && next.Protocol != "UDP" {
		return nil, errors.New("请选择 TCP 或 UDP")
	}
	port, err := ValidatePortSpec(next.Port)
	if err != nil || strings.Contains(port, ",") {
		return nil, errors.New("请填写单个端口或连续端口段")
	}
	source, err := inputSource(next.RemoteAddress, family)
	if err != nil {
		return nil, err
	}
	args := []string{"-R", "INPUT", pos}
	if source != "Any" {
		args = append(args, "-s", source)
	}
	args = append(args, "-p", strings.ToLower(next.Protocol), "--dport", strings.ReplaceAll(port, "-", ":"))
	verdict := "ACCEPT"
	if next.Action == "Block" {
		verdict = "DROP"
	} else if next.Action != "Allow" {
		return nil, errors.New("规则策略无效")
	}
	remark := next.Remark
	if strings.ContainsAny(remark, "\x00\r\n\"\\") || strings.HasPrefix(remark, "MSP-") || strings.HasPrefix(remark, "-") || len(remark) > 235 {
		return nil, errors.New("请检查规则描述的长度和特殊字符")
	}
	// A rule without a target continues to the next rule. Retain its position
	// and original verdict so enabling it again does not reorder the chain.
	if !next.Enabled {
		remark = disabledPrefix + verdict + ":" + remark
	}
	if remark != "" {
		args = append(args, "-m", "comment", "--comment", remark)
	}
	if next.Enabled {
		args = append(args, "-j", verdict)
	}
	return args, nil
}

func changeIPTablesInput(ctx context.Context, op SystemChange) error {
	name, family := "iptables", "IPv4"
	if strings.HasPrefix(op.ID, "IPv6-") {
		name, family = "ip6tables", "IPv6"
	}
	snapshot, err := tool(ctx, name, "-w", "2", "-S", "INPUT")
	if err != nil {
		return err
	}
	for i, rule := range inputSnapshot(snapshot, family) {
		if rule.EditID == "" || rule.EditID != op.ID {
			continue
		}
		args, err := inputArgs(i+1, family, op.Next)
		if err != nil {
			return err
		}
		_, err = tool(ctx, name, append([]string{"-w", "2"}, args...)...)
		return err
	}
	return errors.New("系统规则已变化，请刷新后重试")
}
