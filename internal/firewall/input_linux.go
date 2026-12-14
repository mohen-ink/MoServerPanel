package firewall

import (
	"context"
	"errors"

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

func listIPTablesFamily(ctx context.Context, bin, family string) ([]SystemRule, error) {
	raw, err := tool(ctx, bin, "-w", "2", "-S", "INPUT")
	if err != nil {
		return nil, err
	}
	rules := inputSnapshot(raw, family)
	for _, sub := range extractInputSubchains(raw) {
		subRaw, err := tool(ctx, bin, "-w", "2", "-S", sub)
		if err != nil {
			continue
		}
		rules = append(rules, chainSnapshot(subRaw, family, sub)...)
	}
	return rules, nil
}

func listIPTablesInput(ctx context.Context) ([]SystemRule, error) {
	rules, err := listIPTablesFamily(ctx, "iptables", "IPv4")
	if err != nil {
		return nil, err
	}
	if v6, err := listIPTablesFamily(ctx, "ip6tables", "IPv6"); err == nil {
		rules = append(rules, v6...)
	}
	return rules, nil
}

func changeIPTablesInput(ctx context.Context, op SystemChange) error {
	family, chain, ok := parseEditIDTarget(op.ID)
	if !ok {
		return errors.New("无效的系统规则标识")
	}
	name := "iptables"
	if family == "IPv6" {
		name = "ip6tables"
	}
	snapshot, err := tool(ctx, name, "-w", "2", "-S", chain)
	if err != nil {
		return err
	}
	for i, rule := range chainSnapshot(snapshot, family, chain) {
		if rule.EditID == "" || rule.EditID != op.ID {
			continue
		}
		args, err := chainRuleArgs(chain, i+1, family, op.Next)
		if err != nil {
			return err
		}
		_, err = tool(ctx, name, append([]string{"-w", "2"}, args...)...)
		return err
	}
	return errors.New("系统规则已变化，请刷新后重试")
}
