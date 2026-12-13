//go:build windows

package firewall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/platformproc"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func CanManageSystemFirewall() bool { return sysinfo.IsElevated() }

func platformPorts() ([]ListeningPort, error) { return scanPorts() }

const allowIPBlock = false

func (m *Manager) replaceRule(ctx context.Context, old, next *config.FirewallRule) error {
	if old != nil {
		if err := m.removeWinRule(ctx, old.WinRuleName); err != nil {
			return err
		}
	}
	if next == nil {
		return nil
	}
	if err := m.applyWinRule(ctx, *next); err != nil {
		if old != nil {
			return errors.Join(err, m.applyWinRule(context.Background(), *old))
		}
		return err
	}
	return nil
}

func listPlatformSystemRules(ctx context.Context) ([]SystemRule, error) {
	return listWindowsSystemRules(ctx)
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func (m *Manager) applyWinRule(ctx context.Context, rule config.FirewallRule) error {
	protos := []string{rule.Protocol}
	if rule.Protocol == "Any" {
		// Windows Firewall forbids -LocalPort when -Protocol is Any, so split into TCP + UDP cleanly.
		protos = []string{"TCP", "UDP"}
	}

	enabledStr := "False"
	if rule.Enabled {
		enabledStr = "True"
	}

	portTokens := strings.Split(rule.Port, ",")
	psPorts := make([]string, 0, len(portTokens))
	for _, p := range portTokens {
		psPorts = append(psPorts, psQuote(strings.TrimSpace(p)))
	}
	portArrayExpr := "@(" + strings.Join(psPorts, ",") + ")"

	remoteExpr := "'Any'"
	if rule.RemoteAddress != "" && !strings.EqualFold(rule.RemoteAddress, "Any") {
		addrs := strings.Split(rule.RemoteAddress, ",")
		psAddrs := make([]string, 0, len(addrs))
		for _, a := range addrs {
			psAddrs = append(psAddrs, psQuote(strings.TrimSpace(a)))
		}
		remoteExpr = "@(" + strings.Join(psAddrs, ",") + ")"
	}

	var script strings.Builder
	script.WriteString("$ErrorActionPreference = 'Stop'\n")
	for _, p := range protos {
		winName := rule.WinRuleName
		displayName := fmt.Sprintf("[MSP] %s", rule.Name)
		if len(protos) > 1 {
			winName = rule.WinRuleName + "-" + p
			displayName = fmt.Sprintf("[MSP] %s (%s)", rule.Name, p)
		}
		script.WriteString(fmt.Sprintf(
			"New-NetFirewallRule -Name %s -DisplayName %s -Group %s -Direction Inbound -Action %s -Protocol %s -LocalPort %s -RemoteAddress %s -Enabled %s -Profile Any -Description %s | Out-Null\n",
			psQuote(winName),
			psQuote(displayName),
			psQuote(RuleGroup),
			rule.Action,
			p,
			portArrayExpr,
			remoteExpr,
			enabledStr,
			psQuote(rule.Remark),
		))
	}

	_, err := runPowerShell(ctx, script.String())
	if err != nil {
		return fmt.Errorf("应用 Windows 防火墙规则失败: %w", err)
	}
	return nil
}

func (m *Manager) removeWinRule(ctx context.Context, winRuleName string) error {
	script := fmt.Sprintf(
		"$ErrorActionPreference = 'Stop'\n"+
			"$targets = @(%s, %s, %s)\n"+
			"$existing = @(Get-NetFirewallRule -Name $targets -ErrorAction SilentlyContinue)\n"+
			"if ($existing.Count -gt 0) {\n"+
			"    $existing | Remove-NetFirewallRule -ErrorAction Stop\n"+
			"}\n"+
			"exit 0\n",
		psQuote(winRuleName),
		psQuote(winRuleName+"-TCP"),
		psQuote(winRuleName+"-UDP"),
	)
	_, err := runPowerShell(ctx, script)
	if err != nil {
		return fmt.Errorf("删除 Windows 防火墙规则失败: %w", err)
	}
	return nil
}

func listWindowsSystemRules(ctx context.Context) ([]SystemRule, error) {
	script := `
$ErrorActionPreference = 'SilentlyContinue'
$portMap = @{}
Get-NetFirewallPortFilter | ForEach-Object { $portMap[$_.InstanceID] = $_ }
$addrMap = @{}
Get-NetFirewallAddressFilter | ForEach-Object { $addrMap[$_.InstanceID] = $_ }

$rules = Get-NetFirewallRule -Direction Inbound | ForEach-Object {
    $pf = $portMap[$_.InstanceID]
    $af = $addrMap[$_.InstanceID]
    $lp = if ($pf -and $pf.LocalPort) { ($pf.LocalPort -join ',') } else { 'Any' }
    $pr = if ($pf -and $pf.Protocol) { [string]$pf.Protocol } else { 'Any' }
    $ra = if ($af -and $af.RemoteAddress) { ($af.RemoteAddress -join ',') } else { 'Any' }
    [PSCustomObject]@{
        name = [string]$_.Name
        displayName = [string]$_.DisplayName
        enabled = ($_.Enabled -eq 'True' -or $_.Enabled -eq 1)
        action = [string]$_.Action
        profile = [string]$_.Profile
        group = [string]$_.Group
        protocol = $pr
        localPort = $lp
        remoteAddress = $ra
        managed = ($_.Group -eq 'MoServerPanel' -or $_.Name -like 'MSP-*')
    }
}
$rules | ConvertTo-Json -Compress
`
	out, err := runPowerShell(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("读取系统防火墙规则失败: %w", err)
	}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" || trimmed == "null" {
		return []SystemRule{}, nil
	}

	var list []SystemRule
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("解析系统防火墙规则失败: %w", err)
		}
	} else {
		var single SystemRule
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, fmt.Errorf("解析系统防火墙规则失败: %w", err)
		}
		list = []SystemRule{single}
	}
	return list, nil
}

func runPowerShell(ctx context.Context, script string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
	}

	fullScript := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8\n" + script
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", fullScript,
	)
	platformproc.Configure(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg != "" {
			return "", fmt.Errorf("%s", errMsg)
		}
		return "", err
	}
	return stdout.String(), nil
}
