package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

type engineContainer struct {
	ID, Image, ImageID, State, Status string
	Names                             []string
	Ports                             []enginePort
}

func (m *Manager) containers(ctx context.Context, all bool) ([]engineContainer, error) {
	path := "/containers/json"
	if all {
		path += "?all=1"
	}
	var rows []engineContainer
	err := m.call(ctx, "GET", path, &rows)
	return rows, err
}

func (m *Manager) ListContainers(ctx context.Context, all bool) ([]ContainerInfo, error) {
	rows, err := m.containers(ctx, all)
	if err != nil {
		return nil, err
	}
	items := make([]ContainerInfo, 0, len(rows))
	running := make([]string, 0, len(rows))
	for _, row := range rows {
		name := row.ID
		if len(row.Names) > 0 {
			name = strings.TrimPrefix(row.Names[0], "/")
		}
		items = append(items, ContainerInfo{ID: row.ID, Name: name, Image: row.Image, State: row.State, Status: row.Status, Ports: FormatPorts(row.Ports)})
		if row.State == "running" {
			running = append(running, row.ID)
		}
	}
	m.statsMu.Lock()
	m.runningIDs = running
	for i := range items {
		if stats, ok := m.statsCache[items[i].ID]; ok && items[i].State == "running" {
			items[i].ContainerStats = &stats
		}
	}
	m.statsMu.Unlock()
	m.TouchStatsSampler()
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if (a.State == "running") != (b.State == "running") {
			return a.State == "running"
		}
		return a.Name < b.Name
	})
	return items, nil
}

func (m *Manager) ContainerAction(ctx context.Context, id, action string) error {
	if err := ValidateContainerID(id); err != nil {
		return err
	}
	switch action {
	case "start", "restart":
	case "stop":
		action += "?t=10"
	default:
		return errors.New("不支持的容器操作")
	}
	return m.call(ctx, "POST", "/containers/"+id+"/"+action, nil)
}

func (m *Manager) RemoveContainer(ctx context.Context, id string, force bool) error {
	if err := ValidateContainerID(id); err != nil {
		return err
	}
	return m.call(ctx, "DELETE", fmt.Sprintf("/containers/%s?force=%t", id, force), nil)
}

func (m *Manager) ContainerLogs(ctx context.Context, id string, tail int, timestamps bool) (string, error) {
	if err := ValidateContainerID(id); err != nil {
		return "", err
	}
	if tail == 0 {
		tail = 200
	}
	tail = max(1, min(2000, tail))
	path := fmt.Sprintf("/containers/%s/logs?stdout=1&stderr=1&tail=%d&timestamps=%t", id, tail, timestamps)
	resp, err := m.do(ctx, m.short, "GET", path, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if len(raw) > limit {
		return "", errors.New("日志超过 8 MiB，请减少读取行数")
	}
	return DemuxDockerLogs(raw), nil
}

var fullContainerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (m *Manager) InspectContainerState(ctx context.Context, id string) (string, error) {
	if err := ValidateContainerID(id); err != nil {
		return "", err
	}
	var info struct {
		ID    string
		State struct{ Running bool }
	}
	if err := m.call(ctx, "GET", "/containers/"+id+"/json", &info); err != nil {
		return "", err
	}
	if !fullContainerID.MatchString(info.ID) {
		return "", errors.New("引擎返回的容器 ID 无效")
	}
	if !info.State.Running {
		return "", errors.New("容器未运行")
	}
	return info.ID, nil
}

func (m *Manager) ExecCommand(ctx context.Context, id, shell string) (*exec.Cmd, error) {
	if shell == "" {
		shell = "/bin/sh"
	}
	if shell != "/bin/sh" && shell != "/bin/bash" {
		return nil, invalid("仅支持 /bin/sh 或 /bin/bash")
	}
	fullID, err := m.InspectContainerState(ctx, id)
	if err != nil {
		return nil, err
	}
	dockerBin, err := exec.LookPath("docker")
	if err != nil {
		return nil, errors.New("未找到 Docker CLI")
	}
	return exec.Command(dockerBin, "exec", "-it", fullID, shell), nil
}

func (m *Manager) ListNetworks(ctx context.Context) ([]NetworkInfo, error) {
	items := []NetworkInfo{}
	err := m.call(ctx, "GET", "/networks", &items)
	return items, err
}

func (m *Manager) CreateContainer(ctx context.Context, req CreateContainerRequest) (string, error) {
	body, err := BuildContainerCreateBody(req)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	path := "/containers/create"
	if req.Name != "" {
		path += "?name=" + url.QueryEscape(req.Name)
	}
	resp, err := m.do(ctx, m.short, "POST", path, bytes.NewReader(data))
	if err != nil {
		var engine *EngineError
		if errors.As(err, &engine) && engine.Code == http.StatusNotFound {
			return "", &EngineError{404, "本地镜像不存在，请先到「镜像管理」拉取镜像"}
		}
		return "", err
	}
	defer resp.Body.Close()
	var created struct{ ID string }
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return "", err
	}
	if err := ValidateContainerID(created.ID); err != nil {
		return "", err
	}
	if err := m.ContainerAction(ctx, created.ID, "start"); err != nil {
		if rollback := m.RemoveContainer(context.WithoutCancel(ctx), created.ID, false); rollback != nil {
			return "", fmt.Errorf("启动失败：%v，回滚失败，请检查容器 %s：%v", err, created.ID, rollback)
		}
		return "", fmt.Errorf("启动失败，已删除新建容器：%w", err)
	}
	return created.ID, nil
}

func (m *Manager) inspectContainerRaw(ctx context.Context, id string) ([]byte, error) {
	if err := ValidateContainerID(id); err != nil {
		return nil, err
	}
	resp, err := m.do(ctx, m.short, "GET", "/containers/"+id+"/json", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (m *Manager) InspectContainerConfig(ctx context.Context, id string) (ContainerEditConfig, error) {
	raw, err := m.inspectContainerRaw(ctx, id)
	if err != nil {
		return ContainerEditConfig{}, err
	}
	cfg, _, err := ParseContainerInspect(raw)
	return cfg, err
}

func (m *Manager) renameContainer(ctx context.Context, id, name string) error {
	return m.call(ctx, "POST", "/containers/"+id+"/rename?name="+url.QueryEscape(name), nil)
}

func (m *Manager) RecreateContainer(ctx context.Context, id string, req CreateContainerRequest) (string, error) {
	raw, err := m.inspectContainerRaw(ctx, id)
	if err != nil {
		return "", err
	}
	existing, meta, err := ParseContainerInspect(raw)
	if err != nil {
		return "", err
	}
	if !fullContainerID.MatchString(existing.ID) {
		return "", errors.New("引擎返回的容器 ID 无效")
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = existing.Name
	}

	body, err := BuildContainerCreateBody(req)
	if err != nil {
		return "", err
	}
	if len(meta.Labels) > 0 {
		body["Labels"] = meta.Labels
	}
	if meta.User != "" {
		body["User"] = meta.User
	}
	if meta.WorkingDir != "" {
		body["WorkingDir"] = meta.WorkingDir
	}
	if len(meta.Entrypoint) > 0 {
		body["Entrypoint"] = meta.Entrypoint
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	backupName := fmt.Sprintf("%s_msp_bak_%s", existing.Name, hex.EncodeToString(rnd[:]))

	wasRunning := existing.Running
	if wasRunning {
		if err := m.ContainerAction(ctx, existing.ID, "stop"); err != nil {
			return "", fmt.Errorf("停止原容器失败: %w", err)
		}
	}

	rollbackOld := func(cause error, newID string) (string, error) {
		rctx := context.WithoutCancel(ctx)
		if newID != "" {
			_ = m.RemoveContainer(rctx, newID, true)
		}
		if rerr := m.renameContainer(rctx, existing.ID, existing.Name); rerr != nil {
			return "", fmt.Errorf("%w（且恢复原容器名称失败: %v，原容器当前名称为 %s）", cause, rerr, backupName)
		}
		if wasRunning {
			if serr := m.ContainerAction(rctx, existing.ID, "start"); serr != nil {
				return "", fmt.Errorf("%w（已恢复原容器名，但重启原容器失败: %v）", cause, serr)
			}
		}
		return "", fmt.Errorf("%w（已自动回滚原容器）", cause)
	}

	if err := m.renameContainer(ctx, existing.ID, backupName); err != nil {
		if wasRunning {
			_ = m.ContainerAction(context.WithoutCancel(ctx), existing.ID, "start")
		}
		return "", fmt.Errorf("重命名原容器失败: %w", err)
	}

	path := "/containers/create?name=" + url.QueryEscape(req.Name)
	resp, err := m.do(ctx, m.short, "POST", path, bytes.NewReader(data))
	if err != nil {
		var engine *EngineError
		if errors.As(err, &engine) && engine.Code == http.StatusNotFound {
			return rollbackOld(&EngineError{404, "本地镜像不存在，请先到「镜像管理」拉取镜像"}, "")
		}
		return rollbackOld(fmt.Errorf("创建新容器失败: %w", err), "")
	}
	defer resp.Body.Close()
	var created struct{ ID string }
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return rollbackOld(fmt.Errorf("解析新容器响应失败: %w", err), "")
	}
	if err := ValidateContainerID(created.ID); err != nil {
		return rollbackOld(err, "")
	}

	if wasRunning {
		if err := m.ContainerAction(ctx, created.ID, "start"); err != nil {
			return rollbackOld(fmt.Errorf("启动新容器失败: %w", err), created.ID)
		}
	}

	if err := m.RemoveContainer(context.WithoutCancel(ctx), existing.ID, false); err != nil {
		return created.ID, nil
	}
	return created.ID, nil
}
