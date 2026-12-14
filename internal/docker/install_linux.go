package docker

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
	"github.com/mohen-ink/MoServerPanel/internal/native"
)

func (m *Manager) InstallDocker(ctx context.Context, raw InstallDockerRequest, panelProxyURL string, rec *jobs.Recorder) error {
	req, err := ValidateInstallRequest(raw)
	if err != nil {
		return err
	}
	lock, err := native.InstallLock()
	if err != nil {
		return err
	}
	defer lock.Close()

	rec.SetStage("检查系统环境")
	if _, err := exec.LookPath("docker"); err == nil {
		return errors.New("当前系统已安装 docker，拒绝覆盖或卸载现有环境")
	}

	osRelease, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return fmt.Errorf("无法读取 /etc/os-release: %w", err)
	}
	distro, codename := ParseOSRelease(string(osRelease))
	if (distro != "debian" && distro != "ubuntu") || codename == "" {
		return fmt.Errorf("一键安装目前仅支持 Debian / Ubuntu（检测到 ID=%q, CODENAME=%q）", distro, codename)
	}
	archOut, err := native.Command(ctx, "dpkg", "--print-architecture").Output()
	if err != nil {
		return fmt.Errorf("检测系统架构失败: %w", err)
	}
	arch := strings.TrimSpace(string(archOut))
	if arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("一键安装仅支持 amd64 / arm64 架构（当前为 %s）", arch)
	}
	rec.Log(fmt.Sprintf("系统检查通过：%s %s (%s)", distro, codename, arch))

	mirrorBase, err := InstallMirrorBase(req.Mirror)
	if err != nil {
		return err
	}
	rec.Log(fmt.Sprintf("安装源：%s (%s)", req.Mirror, mirrorBase))

	var effectiveProxy string
	switch req.ProxyMode {
	case "panel":
		effectiveProxy = strings.TrimSpace(panelProxyURL)
		if effectiveProxy == "" {
			return errors.New("当前节点未配置面板代理，请改用直连或自定义代理")
		}
		rec.Log("使用节点面板代理：" + RedactProxyURL(effectiveProxy))
	case "custom":
		effectiveProxy = req.ProxyURL
		rec.Log("使用自定义代理：" + RedactProxyURL(effectiveProxy))
	default:
		rec.Log("网络模式：直连")
	}

	var aptProxyConfPath string
	if effectiveProxy != "" {
		conf, convertedSocks, err := APTProxyConfig(effectiveProxy)
		if err != nil {
			return err
		}
		if convertedSocks {
			rec.Log("检测到 socks5:// 代理，APT 将自动使用 socks5h://（DNS 经代理转发）")
		}
		tmp, err := os.CreateTemp("", ".msp-apt-proxy-*.conf")
		if err != nil {
			return fmt.Errorf("创建临时 APT 代理配置失败: %w", err)
		}
		aptProxyConfPath = tmp.Name()
		defer os.Remove(aptProxyConfPath)
		if err := tmp.Chmod(0o600); err != nil {
			tmp.Close()
			return err
		}
		if _, err := tmp.WriteString(conf); err != nil {
			tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
	}

	aptArgs := func(sub ...string) []string {
		args := []string{"-q"}
		if aptProxyConfPath != "" {
			args = append(args, "-c", aptProxyConfPath)
		}
		args = append(args, "-o", "DPkg::Lock::Timeout=30")
		return append(args, sub...)
	}

	rec.SetStage("安装基础依赖")
	if err := runLoggedCommand(ctx, rec, "apt-get", aptArgs("update")...); err != nil {
		return fmt.Errorf("apt-get update 失败: %w", err)
	}
	if err := runLoggedCommand(ctx, rec, "apt-get", aptArgs("-y", "--no-install-recommends", "install", "ca-certificates", "gnupg")...); err != nil {
		return fmt.Errorf("安装基础依赖失败: %w", err)
	}

	rec.SetStage("下载 Docker GPG 密钥")
	gpgURL := fmt.Sprintf("%s/%s/gpg", mirrorBase, distro)
	rec.Log("下载密钥：" + gpgURL)
	gpgBytes, err := downloadBytes(ctx, gpgURL, effectiveProxy, 256<<10)
	if err != nil {
		return fmt.Errorf("下载 Docker GPG 密钥失败: %w", err)
	}
	if !bytes.Contains(gpgBytes, []byte("PGP PUBLIC KEY")) && len(gpgBytes) < 128 {
		return errors.New("下载到的 Docker GPG 密钥内容异常")
	}
	if err := os.MkdirAll("/etc/apt/keyrings", 0o755); err != nil {
		return fmt.Errorf("创建 /etc/apt/keyrings 失败: %w", err)
	}
	const keyringPath = "/etc/apt/keyrings/docker.asc"
	if err := atomicWriteFile(keyringPath, gpgBytes, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", keyringPath, err)
	}

	rec.SetStage("配置 Docker APT 软件源")
	repoLine := fmt.Sprintf("deb [arch=%s signed-by=%s] %s/%s %s stable\n", arch, keyringPath, mirrorBase, distro, codename)
	if err := os.MkdirAll("/etc/apt/sources.list.d", 0o755); err != nil {
		return fmt.Errorf("创建 sources.list.d 目录失败: %w", err)
	}
	if err := atomicWriteFile("/etc/apt/sources.list.d/docker.list", []byte(repoLine), 0o644); err != nil {
		return fmt.Errorf("写入 docker.list 失败: %w", err)
	}

	rec.SetStage("安装 Docker CE 与 Compose 插件")
	if err := runLoggedCommand(ctx, rec, "apt-get", aptArgs("update")...); err != nil {
		return fmt.Errorf("刷新 Docker 软件源失败: %w", err)
	}
	if err := runLoggedCommand(ctx, rec, "apt-get", aptArgs("-y", "install",
		"docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin")...); err != nil {
		return fmt.Errorf("安装 Docker CE 失败: %w", err)
	}

	wroteDaemonConfig := false
	if len(req.RegistryMirrors) > 0 || (req.ConfigureDaemonProxy && effectiveProxy != "") {
		rec.SetStage("写入镜像源与代理配置")
		view := DaemonConfigView{RegistryMirrors: req.RegistryMirrors}
		if req.ConfigureDaemonProxy && effectiveProxy != "" {
			view.HTTPProxy = effectiveProxy
			view.HTTPSProxy = effectiveProxy
			view.NoProxy = req.NoProxy
			if view.NoProxy == "" {
				view.NoProxy = DefaultNoProxy
			}
		}
		prev, _ := os.ReadFile(defaultDaemonConfigPath)
		merged, err := MergeDaemonConfig(prev, view)
		if err != nil {
			return fmt.Errorf("生成 daemon.json 失败: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(defaultDaemonConfigPath), 0o755); err != nil {
			return fmt.Errorf("创建 /etc/docker 失败: %w", err)
		}
		if err := atomicWriteFile(defaultDaemonConfigPath, merged, 0o644); err != nil {
			return fmt.Errorf("写入 daemon.json 失败: %w", err)
		}
		wroteDaemonConfig = true
		rec.Log("已写入 /etc/docker/daemon.json")
	}

	rec.SetStage("启动并验证 Docker 服务")
	if err := runLoggedCommand(ctx, rec, "systemctl", "enable", "--now", "docker.service"); err != nil {
		return fmt.Errorf("启用 docker.service 失败: %w", err)
	}
	if wroteDaemonConfig {
		if err := runLoggedCommand(ctx, rec, "systemctl", "restart", "docker.service"); err != nil {
			return fmt.Errorf("重启 docker.service 应用配置失败: %w", err)
		}
	}
	if err := m.waitPing(ctx, 15*time.Second); err != nil {
		return err
	}
	st := m.Status(ctx)
	msg := fmt.Sprintf("Docker %s 安装完成", st.Version)
	if st.ComposeVersion != "" {
		msg += fmt.Sprintf("（Compose %s）", st.ComposeVersion)
	}
	rec.Log(msg)
	rec.SetMessage(msg)
	return nil
}

func downloadBytes(ctx context.Context, targetURL, proxyRaw string, maxBytes int64) ([]byte, error) {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	if strings.TrimSpace(proxyRaw) != "" {
		norm, err := ValidateProxyURL(proxyRaw)
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(norm)
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(parsed)
	}
	client := &http.Client{Transport: transport, Timeout: 35 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("响应内容超过大小限制")
	}
	return data, nil
}

func runLoggedCommand(ctx context.Context, rec *jobs.Recorder, name string, args ...string) error {
	cmd := native.Command(ctx, name, args...)
	cmd.Env = append(cmd.Env, "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return err
	}
	pw.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pr.Close()
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 16<<10), 256<<10)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" {
				rec.Log(line)
			}
		}
	}()
	waitErr := cmd.Wait()
	<-done
	return waitErr
}
