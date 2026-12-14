package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/native"
)

const defaultDaemonConfigPath = "/etc/docker/daemon.json"

func (m *Manager) GetDaemonConfig(ctx context.Context, panelProxyURL string) DaemonConfigState {
	st := m.Status(ctx)
	state := DaemonConfigState{
		DaemonConfigView:    DaemonConfigView{RegistryMirrors: []string{}},
		ConfigFile:          defaultDaemonConfigPath,
		SupportsJSONProxy:   !st.Running || ParseDockerMajorVersion(st.Version) >= 23,
		SystemdProxyFiles:   detectSystemdProxyDropIns(),
		RunningContainers:   st.RunningContainers,
		PanelProxyURL:       RedactProxyURL(panelProxyURL),
		PanelProxyAvailable: strings.TrimSpace(panelProxyURL) != "",
	}
	state.CustomConfigFile, state.HasMirrorFlag = detectDockerExecFlags(ctx)

	raw, err := os.ReadFile(defaultDaemonConfigPath)
	if err == nil {
		state.Exists = true
		view, parseErr := ParseDaemonConfig(raw)
		if parseErr != nil {
			state.RawError = parseErr.Error()
		} else {
			state.DaemonConfigView = view
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		state.RawError = fmt.Sprintf("读取 %s 失败: %v", defaultDaemonConfigPath, err)
	}
	return state
}

func (m *Manager) SaveDaemonConfig(ctx context.Context, req DaemonConfigUpdate, panelProxyURL string) (DaemonConfigState, error) {
	m.daemonMu.Lock()
	defer m.daemonMu.Unlock()

	st := m.Status(ctx)
	customConfig, hasMirrorFlag := detectDockerExecFlags(ctx)
	if customConfig {
		return DaemonConfigState{}, fmt.Errorf("%w: docker.service 启动参数包含自定义 --config-file，拒绝盲写默认 %s", ErrDaemonConflict, defaultDaemonConfigPath)
	}

	view := DaemonConfigView{
		RegistryMirrors: req.RegistryMirrors,
	}
	mode := strings.ToLower(strings.TrimSpace(req.ProxyMode))
	if mode == "" {
		mode = "off"
	}
	switch mode {
	case "off":
		// Clear proxy keys in daemon.json.
	case "panel":
		resolved := strings.TrimSpace(panelProxyURL)
		if resolved == "" {
			return DaemonConfigState{}, fmt.Errorf("%w: 当前节点未配置或未检测到面板代理，请先在「面板设置」中配置网络代理", ErrInvalidInput)
		}
		view.HTTPProxy = resolved
		view.HTTPSProxy = resolved
		view.NoProxy = strings.TrimSpace(req.NoProxy)
		if view.NoProxy == "" {
			view.NoProxy = DefaultNoProxy
		}
	case "custom":
		view.HTTPProxy = strings.TrimSpace(req.HTTPProxy)
		view.HTTPSProxy = strings.TrimSpace(req.HTTPSProxy)
		if view.HTTPProxy == "" && view.HTTPSProxy == "" {
			return DaemonConfigState{}, fmt.Errorf("%w: 选择自定义代理时请至少填写 HTTP 或 HTTPS 代理地址", ErrInvalidInput)
		}
		view.NoProxy = strings.TrimSpace(req.NoProxy)
		if view.NoProxy == "" {
			view.NoProxy = DefaultNoProxy
		}
	default:
		return DaemonConfigState{}, fmt.Errorf("%w: 不支持的代理模式 %q", ErrInvalidInput, req.ProxyMode)
	}

	if hasMirrorFlag && len(view.RegistryMirrors) > 0 {
		return DaemonConfigState{}, fmt.Errorf("%w: docker.service 启动参数已配置 --registry-mirror，同时写入 daemon.json 会导致 Docker 无法启动", ErrDaemonConflict)
	}
	if st.Running && ParseDockerMajorVersion(st.Version) > 0 && ParseDockerMajorVersion(st.Version) < 23 && (view.HTTPProxy != "" || view.HTTPSProxy != "") {
		return DaemonConfigState{}, fmt.Errorf("%w: 当前 Docker 版本（%s）低于 23.0，不支持在 daemon.json 中配置 proxies", ErrInvalidInput, st.Version)
	}

	var prev []byte
	prevExisted := false
	if existing, err := os.ReadFile(defaultDaemonConfigPath); err == nil {
		prev = existing
		prevExisted = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return DaemonConfigState{}, fmt.Errorf("读取 %s 失败: %w", defaultDaemonConfigPath, err)
	}

	merged, err := MergeDaemonConfig(prev, view)
	if err != nil {
		return DaemonConfigState{}, err
	}
	if err := validateDaemonJSONWithDockerd(ctx, merged); err != nil {
		return DaemonConfigState{}, err
	}

	if err := os.MkdirAll(filepath.Dir(defaultDaemonConfigPath), 0o755); err != nil {
		return DaemonConfigState{}, fmt.Errorf("创建 /etc/docker 目录失败: %w", err)
	}
	if prevExisted {
		_ = atomicWriteFile(defaultDaemonConfigPath+".bak", prev, 0o600)
	}
	if err := atomicWriteFile(defaultDaemonConfigPath, merged, 0o644); err != nil {
		return DaemonConfigState{}, fmt.Errorf("写入 %s 失败: %w", defaultDaemonConfigPath, err)
	}

	if req.Restart {
		if err := m.restartAndWaitDocker(ctx); err != nil {
			rollbackErr := restoreDaemonConfig(prev, prevExisted)
			_, _ = native.Command(context.WithoutCancel(ctx), "systemctl", "restart", "docker.service").CombinedOutput()
			return DaemonConfigState{}, errors.Join(fmt.Errorf("重启 Docker 失败，已自动回滚原配置: %w", err), rollbackErr)
		}
	}
	return m.GetDaemonConfig(ctx, panelProxyURL), nil
}

func (m *Manager) restartAndWaitDocker(ctx context.Context) error {
	restartCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if out, err := native.Command(restartCtx, "systemctl", "restart", "docker.service").CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return m.waitPing(ctx, 15*time.Second)
}

func (m *Manager) waitPing(ctx context.Context, timeout time.Duration) error {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		if err := m.ping(waitCtx); err == nil {
			return nil
		} else {
			lastErr = err
		}
		select {
		case <-waitCtx.Done():
			if lastErr != nil {
				return fmt.Errorf("Docker 服务未就绪: %w", lastErr)
			}
			return waitCtx.Err()
		case <-ticker.C:
		}
	}
}

func restoreDaemonConfig(prev []byte, existed bool) error {
	if !existed {
		if err := os.Remove(defaultDaemonConfigPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return atomicWriteFile(defaultDaemonConfigPath, prev, 0o644)
}

func validateDaemonJSONWithDockerd(ctx context.Context, data []byte) error {
	dockerd, err := exec.LookPath("dockerd")
	if err != nil {
		return nil
	}
	tmp, err := os.CreateTemp("", ".msp-daemon-*.json")
	if err != nil {
		return nil
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	vctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := native.Command(vctx, dockerd, "--validate", "--config-file", tmpPath).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "unknown flag") || strings.Contains(msg, "flag provided but not defined") {
		return nil
	}
	return fmt.Errorf("%w: dockerd 配置校验未通过: %s", ErrInvalidInput, msg)
}

func detectDockerExecFlags(ctx context.Context) (bool, bool) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := native.Command(cctx, "systemctl", "show", "--property=ExecStart", "--value", "docker.service").Output()
	if err != nil {
		return false, false
	}
	return InspectDockerExecFlags(string(out))
}

func detectSystemdProxyDropIns() []string {
	matches, err := filepath.Glob("/etc/systemd/system/docker.service.d/*.conf")
	if err != nil || len(matches) == 0 {
		return []string{}
	}
	found := []string{}
	for _, p := range matches {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		upper := strings.ToUpper(string(data))
		if strings.Contains(upper, "HTTP_PROXY") || strings.Contains(upper, "HTTPS_PROXY") {
			found = append(found, p)
		}
	}
	return found
}

func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".msp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
