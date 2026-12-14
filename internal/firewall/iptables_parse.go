package firewall

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// Match complete chain port rules only. Extra matches, jumps and policies are
// displayed verbatim and never reconstructed from partial data.
var (
	chainPortPattern = regexp.MustCompile(`^-A ([A-Za-z0-9_.-]+)(?: -s ([0-9a-fA-F.:/]+))? -p (tcp|udp)(?: -m (tcp|udp))? --dport ([0-9]+(?::[0-9]+)?)(?: -m comment --comment (?:"([^"\\]*)"|([^"\\ ]+)))?(?: -j (ACCEPT|DROP))?$`)
	managedComment   = regexp.MustCompile(` --comment "?MSP-[a-f0-9]{12}"?(?: |$)`)
	inputJumpPattern = regexp.MustCompile(`^-A INPUT -j ([A-Za-z0-9_.-]+)$`)
	safeChainName    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

const disabledPrefix = "MSP-disabled:"

func isSkippedJumpChain(chain string) bool {
	switch chain {
	case "", "ACCEPT", "DROP", "REJECT", "RETURN", "LOG", "MASQUERADE", "SNAT", "DNAT", "MARK", "CONNMARK", "TCPMSS":
		return true
	}
	upper := strings.ToUpper(chain)
	for _, prefix := range []string{"F2B-", "DOCKER", "UFW-", "UFW6-", "TS-", "CALI-", "KUBE-", "CNI-", "LIBVIRT", "VIRBR"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

// extractInputSubchains returns unique user-defined chains jumped unconditionally from INPUT
// (such as 1PANEL_BASIC_BEFORE / 1PANEL_BASIC / 1PANEL_BASIC_AFTER), skipping Fail2Ban/Docker/UFW chains.
func extractInputSubchains(inputOutput string) []string {
	seen := map[string]bool{"INPUT": true}
	var chains []string
	for _, line := range strings.Split(inputOutput, "\n") {
		m := inputJumpPattern.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		target := m[1]
		if seen[target] || isSkippedJumpChain(target) {
			continue
		}
		seen[target] = true
		chains = append(chains, target)
		if len(chains) >= 8 {
			break
		}
	}
	return chains
}

func parseChainRule(chain, line, family string) (SystemRule, bool) {
	item := SystemRule{
		Name:        line,
		DisplayName: line,
		Profile:     "iptables",
		Family:      family,
		Enabled:     true,
		Action:      "—",
		Managed:     managedComment.MatchString(line),
	}
	if chain != "INPUT" {
		item.Group = chain
	}
	match := chainPortPattern.FindStringSubmatch(line)
	if match == nil || match[1] != chain || item.Managed || (match[4] != "" && match[4] != match[3]) {
		return item, false
	}
	port, err := ValidatePortSpec(strings.ReplaceAll(match[5], ":", "-"))
	if err != nil {
		return item, false
	}
	source, err := inputSource(match[2], family)
	if err != nil {
		return item, false
	}
	remark, verdict := match[6]+match[7], match[8]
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
	item.Protocol = strings.ToUpper(match[3])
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

func chainEditID(family, chain string, generation [32]byte, index int) string {
	if chain == "INPUT" {
		return fmt.Sprintf("%s-%x-%d", family, generation[:16], index)
	}
	return fmt.Sprintf("%s:%s-%x-%d", family, chain, generation[:16], index)
}

func parseEditIDTarget(editID string) (family, chain string, ok bool) {
	prefix, _, found := strings.Cut(editID, "-")
	if !found {
		return "", "", false
	}
	if fam, ch, hasChain := strings.Cut(prefix, ":"); hasChain {
		if (fam != "IPv4" && fam != "IPv6") || !safeChainName.MatchString(ch) {
			return "", "", false
		}
		return fam, ch, true
	}
	if prefix != "IPv4" && prefix != "IPv6" {
		return "", "", false
	}
	return prefix, "INPUT", true
}

func chainSnapshot(output, family, chain string) []SystemRule {
	generation := sha256.Sum256([]byte(family + ":" + chain + "\n" + output))
	if chain == "INPUT" {
		generation = sha256.Sum256([]byte(family + "\n" + output))
	}
	prefix := "-A " + chain + " "
	result := []SystemRule{}
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		item, editable := parseChainRule(chain, line, family)
		if editable {
			item.EditID = chainEditID(family, chain, generation, len(result)+1)
		}
		result = append(result, item)
	}
	return result
}

func inputSnapshot(output, family string) []SystemRule {
	return chainSnapshot(output, family, "INPUT")
}

func chainRuleArgs(chain string, index int, family string, next *RuleInput) ([]string, error) {
	pos := strconv.Itoa(index)
	if next == nil {
		return []string{"-D", chain, pos}, nil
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
	args := []string{"-R", chain, pos}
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

func inputArgs(index int, family string, next *RuleInput) ([]string, error) {
	return chainRuleArgs("INPUT", index, family, next)
}

func isCatchAllDropInputLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "-A INPUT ") {
		return false
	}
	fields := strings.Fields(trimmed)
	if len(fields) < 4 {
		return false
	}
	// Detect unconditional jump to *_AFTER default-drop chain (e.g. 1PANEL_BASIC_AFTER)
	if len(fields) == 4 && fields[2] == "-j" && strings.HasSuffix(strings.ToUpper(fields[3]), "_AFTER") {
		return true
	}
	// Detect catch-all DROP / REJECT without --dport / -s / -i restrictions
	target := ""
	hasFilter := false
	for i := 2; i < len(fields); i++ {
		switch fields[i] {
		case "-j":
			if i+1 < len(fields) {
				target = fields[i+1]
				i++
			}
		case "-s", "--source", "-i", "--in-interface", "--dport", "--dports", "--sport", "--sports":
			hasFilter = true
			i++
		case "-m":
			if i+1 < len(fields) && fields[i+1] != "comment" && fields[i+1] != "tcp" && fields[i+1] != "udp" {
				hasFilter = true
			}
			i++
		case "--comment":
			i++
		case "-p":
			i++
		}
	}
	return !hasFilter && (target == "DROP" || target == "REJECT")
}

// iptablesAllowInsertIndex returns the 1-based INPUT rule index where a new
// Allow (ACCEPT) rule should be inserted so that it sits before any catch-all
// DROP/REJECT rule (and after any leading f2b-* rules when present).
// Returning 0 means appending (-A INPUT) is already optimal.
func iptablesAllowInsertIndex(inputOutput string) int {
	rulePos := 0
	firstCatchAll := 0
	for _, line := range strings.Split(inputOutput, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "-A INPUT ") {
			continue
		}
		rulePos++
		if firstCatchAll == 0 && isCatchAllDropInputLine(line) {
			firstCatchAll = rulePos
		}
	}
	return firstCatchAll
}
