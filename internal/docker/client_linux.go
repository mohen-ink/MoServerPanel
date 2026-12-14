package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const socketPath = "/var/run/docker.sock"

type Manager struct {
	baseCtx       context.Context
	short, stream *http.Client
	versionMu     sync.Mutex
	prefix        string
	negotiated    bool

	composeBusy sync.Map
	// Informational only. External writes always require explicit consent.
	adopted sync.Map // project name -> primary config file saved during this process

	daemonMu sync.Mutex

	statsMu    sync.Mutex
	statsCache map[string]ContainerStats
	runningIDs []string
	lastAccess time.Time
	sampling   bool
}

func NewManager(ctx context.Context) *Manager {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		IdleConnTimeout: 30 * time.Second,
	}
	return &Manager{baseCtx: ctx,
		short:  &http.Client{Transport: transport, Timeout: 15 * time.Second},
		stream: &http.Client{Transport: transport},
	}
}

type EngineError struct {
	Code    int
	Message string
}

func (e *EngineError) Error() string { return e.Message }

func request(ctx context.Context, client *http.Client, method, path string, payload io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, payload)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var body struct{ Message string }
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	if body.Message == "" {
		body.Message = resp.Status
	}
	return nil, &EngineError{resp.StatusCode, body.Message}
}

var apiVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

func (m *Manager) ping(ctx context.Context) error {
	resp, err := request(ctx, m.short, "GET", "/_ping", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(body)) != "OK" {
		return errors.New("Docker Socket 探测响应异常")
	}
	prefix := ""
	if v := resp.Header.Get("API-Version"); apiVersion.MatchString(v) {
		prefix = "/v" + v
	}
	m.versionMu.Lock()
	m.prefix, m.negotiated = prefix, true
	m.versionMu.Unlock()
	return nil
}

func (m *Manager) do(ctx context.Context, client *http.Client, method, path string, payload io.Reader) (*http.Response, error) {
	m.versionMu.Lock()
	prefix, ready := m.prefix, m.negotiated
	m.versionMu.Unlock()
	if !ready {
		if err := m.ping(ctx); err != nil {
			return nil, err
		}
		m.versionMu.Lock()
		prefix = m.prefix
		m.versionMu.Unlock()
	}
	return request(ctx, client, method, prefix+path, payload)
}

func (m *Manager) call(ctx context.Context, method, path string, out any) error {
	resp, err := m.do(ctx, m.short, method, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (m *Manager) Status(ctx context.Context) Status {
	binary, lookupErr := exec.LookPath("docker")
	st := Status{Installed: lookupErr == nil}
	if err := m.ping(ctx); err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED):
			if st.Installed {
				st.CanStart = true
				st.Diagnostic = "Docker 服务未运行"
			} else {
				st.Diagnostic = "Docker 未安装"
			}
		case errors.Is(err, os.ErrPermission):
			st.Diagnostic = "没有访问 Docker Socket 的权限，请检查面板服务账户"
		default:
			st.Diagnostic = "Docker Socket 或服务异常：" + err.Error()
		}
		return st
	}
	st.Running = true
	var info struct {
		ServerVersion                         string
		Containers, ContainersRunning, Images int
	}
	if err := m.call(ctx, "GET", "/info", &info); err != nil {
		st.Diagnostic = "读取 Docker 引擎信息失败：" + err.Error()
	} else {
		st.Version, st.Containers, st.RunningContainers, st.Images = info.ServerVersion, info.Containers, info.ContainersRunning, info.Images
	}
	if binary != "" {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, binary, "compose", "version", "--short").Output(); err == nil {
			st.ComposeVersion = strings.TrimSpace(string(out))
		}
	}
	return st
}

func (m *Manager) StartService(ctx context.Context) error {
	start, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(start, "systemctl", "enable", "--now", "docker.service").CombinedOutput(); err != nil {
		return fmt.Errorf("启动 Docker 失败: %w %s", err, strings.TrimSpace(string(out)))
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := m.ping(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Docker 服务未就绪: %w", err)
		case <-ticker.C:
		}
	}
}
