package firewall

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func modify(ctx context.Context, rule config.FirewallRule, add bool) error {
	switch rule.Backend {
	case "ufw":
		return modifyUFW(ctx, rule, add)
	case "firewalld":
		return modifyFirewalld(ctx, rule, add)
	case "iptables":
		return modifyIPTables(ctx, rule, add)
	}
	return errors.New("没有可管理的系统防火墙")
}

func modifyUFW(ctx context.Context, rule config.FirewallRule, add bool) error {
	status, err := tool(ctx, "ufw", "status", "numbered")
	if err != nil {
		return err
	}
	marker := "# " + rule.WinRuleName
	var owned []int
	port := strings.ReplaceAll(rule.Port, "-", ":") + "/" + strings.ToLower(rule.Protocol)
	if rule.Protocol == "IP" {
		port = "Anywhere"
	}
	for _, line := range strings.Split(status, "\n") {
		index, body, ok := strings.Cut(strings.TrimSpace(line), "]")
		if !ok || !strings.HasPrefix(index, "[") {
			continue
		}
		number, err := strconv.Atoi(strings.TrimSpace(index[1:]))
		if err != nil || number < 1 {
			return errors.New("UFW 规则编号无效")
		}
		fields := strings.Fields(body)
		if len(fields) == 0 {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(line), marker) {
			if fields[0] != port {
				return errors.New("面板标识与实际 UFW 规则不匹配")
			}
			owned = append(owned, number)
		} else if add && (fields[0] == port || fields[0] == strings.Split(port, "/")[0]) && (rule.Protocol != "IP" || strings.Contains(body, rule.RemoteAddress)) {
			return errors.New("端口已有其他 UFW 规则，拒绝覆盖")
		}
	}
	if (len(owned) > 0) == add {
		return nil
	}
	action := "allow"
	if rule.Action == "Block" {
		action = "deny"
	}
	args := []string{action, "in", "proto", strings.ToLower(rule.Protocol), "from", strings.ToLower(rule.RemoteAddress), "to", "any", "port", strings.ReplaceAll(rule.Port, "-", ":"), "comment", rule.WinRuleName}
	if rule.Protocol == "IP" {
		args = []string{"deny", "in", "from", rule.RemoteAddress, "comment", rule.WinRuleName}
	}
	if add {
		if action == "deny" {
			args = append([]string{"insert", "1"}, args...)
		}
		if _, err := tool(ctx, "ufw", args...); err != nil {
			return err
		}
	} else {
		for index := len(owned) - 1; index >= 0; index-- {
			if _, err := tool(ctx, "ufw", "--force", "delete", strconv.Itoa(owned[index])); err != nil {
				return err
			}
		}
	}
	after, err := tool(ctx, "ufw", "status", "numbered")
	if err != nil {
		return err
	}
	if strings.Contains(after, marker) != add {
		return errors.New("UFW 未确认面板规则变更")
	}
	return nil
}

func modifyFirewalld(ctx context.Context, rule config.FirewallRule, add bool) error {
	family, source := "", ""
	if rule.RemoteAddress != "Any" {
		family = ` family="ipv4"`
		if strings.Contains(rule.RemoteAddress, ":") {
			family = ` family="ipv6"`
		}
		source = fmt.Sprintf(` source address="%s"`, rule.RemoteAddress)
	}
	verdict := "accept"
	if rule.Action == "Block" {
		verdict = "drop"
	}
	rich := fmt.Sprintf(`rule%s%s port port="%s" protocol="%s" log prefix="%s" limit value="1/d" %s`, family, source, rule.Port, strings.ToLower(rule.Protocol), rule.WinRuleName, verdict)
	if rule.Protocol == "IP" {
		rich = fmt.Sprintf(`rule%s%s log prefix="%s" limit value="1/d" drop`, family, source, rule.WinRuleName)
	}
	verb, undo := "--add-rich-rule=", "--remove-rich-rule="
	if !add {
		verb, undo = undo, verb
	}
	zone, err := tool(ctx, "firewall-cmd", "--get-default-zone")
	if err != nil {
		return err
	}
	zone = "--zone=" + zone
	changed := false
	for _, permanent := range []bool{false, true} {
		args := []string{zone}
		if permanent {
			args = append(args, "--permanent")
		}
		_, err := tool(ctx, "firewall-cmd", append(args, "--query-rich-rule="+rich)...)
		if err == nil || exitCode(err) == 1 {
			if (err == nil) == add {
				continue
			}
			_, err = tool(ctx, "firewall-cmd", append(args, verb+rich)...)
		}
		if err != nil {
			if changed {
				_, rollback := tool(ctx, "firewall-cmd", zone, undo+rich)
				return errors.Join(err, rollback)
			}
			return err
		}
		changed = true
	}
	return nil
}

func exitCode(err error) int {
	var failure *exec.ExitError
	if errors.As(err, &failure) {
		return failure.ExitCode()
	}
	return -1
}

func modifyIPTables(ctx context.Context, rule config.FirewallRule, add bool) (err error) {
	type operation struct {
		name string
		args []string
	}
	var done []operation
	defer func() {
		if err != nil {
			for index := len(done) - 1; index >= 0; index-- {
				op := done[index]
				_, rollback := tool(ctx, op.name, op.args...)
				err = errors.Join(err, rollback)
			}
		}
	}()
	verdict, create := "ACCEPT", "-A"
	if rule.Action == "Block" {
		verdict, create = "DROP", "-I"
	}
	verb, undo := create, "-D"
	if !add {
		verb, undo = undo, verb
	}
	for _, source := range strings.Split(rule.RemoteAddress, ",") {
		tools := []string{"iptables"}
		if source == "Any" {
			tools = append(tools, "ip6tables")
		} else if strings.Contains(source, ":") {
			tools = []string{"ip6tables"}
		}
		for _, name := range tools {
			for _, proto := range protocols(rule.Protocol) {
				for _, port := range strings.Split(rule.Port, ",") {
					args := []string{"INPUT", "-p", proto, "--dport", strings.ReplaceAll(port, "-", ":")}
					if rule.Protocol == "IP" {
						args = []string{"INPUT"}
					}
					if source != "Any" {
						args = append(args, "-s", source)
					}
					args = append(args, "-m", "comment", "--comment", rule.WinRuleName, "-j", verdict)
					command := func(action string) []string { return append([]string{"-w", "2", action}, args...) }
					_, check := tool(ctx, name, command("-C")...)
					if check != nil && exitCode(check) != 1 {
						return check
					}
					if (check == nil) == add {
						continue
					}
					applyArgs := command(verb)
					if add && rule.Action == "Allow" {
						if dump, dumpErr := tool(ctx, name, "-w", "2", "-S", "INPUT"); dumpErr == nil {
							if pos := iptablesAllowInsertIndex(dump); pos > 0 {
								applyArgs = append([]string{"-w", "2", "-I", "INPUT", strconv.Itoa(pos)}, args[1:]...)
							}
						}
					}
					if _, err = tool(ctx, name, applyArgs...); err != nil {
						return err
					}
					done = append(done, operation{name, command(undo)})
				}
			}
		}
	}
	return nil
}
