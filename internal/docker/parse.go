package docker

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func DemuxDockerLogs(raw []byte) string {
	var out strings.Builder
	for b := raw; len(b) > 0; {
		if len(b) < 8 || b[0] > 2 || b[1] != 0 || b[2] != 0 || b[3] != 0 {
			return string(raw)
		}
		size := binary.BigEndian.Uint32(b[4:8])
		b = b[8:]
		if uint64(size) > uint64(len(b)) {
			return string(raw)
		}
		out.Write(b[:size])
		b = b[size:]
	}
	return out.String()
}

type cpuMemSample struct {
	CPU struct {
		Usage struct {
			Total  uint64   `json:"total_usage"`
			PerCPU []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		Online int    `json:"online_cpus"`
	} `json:"cpu_stats"`
	Memory struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

func CalcCPUAndMemory(prev, curr cpuMemSample) ContainerStats {
	mem := curr.Memory
	stats := ContainerStats{MemUsed: mem.Usage, MemLimit: mem.Limit}
	for _, key := range []string{"total_inactive_file", "inactive_file", "cache"} {
		if n, ok := mem.Stats[key]; ok && n <= mem.Usage {
			stats.MemUsed -= n
			break
		}
	}
	if mem.Limit > 0 {
		stats.MemPercent = float64(stats.MemUsed) / float64(mem.Limit) * 100
	}
	a, b := prev.CPU, curr.CPU
	if a.System > 0 && b.System > a.System && b.Usage.Total >= a.Usage.Total {
		cpus := b.Online
		if cpus == 0 {
			cpus = max(1, len(b.Usage.PerCPU))
		}
		pct := float64(b.Usage.Total-a.Usage.Total) / float64(b.System-a.System) * float64(cpus) * 100
		stats.CPUPercent = &pct
	}
	return stats
}

type enginePort struct {
	IP                      string
	PrivatePort, PublicPort uint16
	Type                    string
}

func FormatPorts(ports []enginePort) []PortMapping {
	result := make([]PortMapping, 0, len(ports))
	seen := make(map[PortMapping]bool)
	for _, p := range ports {
		if p.PrivatePort == 0 {
			continue
		}
		ip := strings.TrimSpace(p.IP)
		if p.PublicPort == 0 {
			ip = ""
		} else if ip == "" {
			ip = "0.0.0.0"
		} else if addr, err := netip.ParseAddr(ip); err == nil {
			ip = addr.Unmap().String()
		}
		protocol := strings.ToLower(strings.TrimSpace(p.Type))
		if protocol == "" {
			protocol = "tcp"
		}
		port := PortMapping{ip, p.PublicPort, p.PrivatePort, protocol}
		if !seen[port] {
			seen[port] = true
			result = append(result, port)
		}
	}
	return result
}

func ParsePullStreamLine(line []byte) (stage, status string, streamErr error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return "", "", nil
	}
	var msg struct {
		ID, Status, Progress, Error string
		ErrorDetail                 struct{ Message string }
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return "", "", err
	}
	if msg.ErrorDetail.Message != "" {
		msg.Error = msg.ErrorDetail.Message
	}
	if msg.Error != "" {
		return msg.Status, "", errors.New(msg.Error)
	}
	status = msg.Status
	if msg.ID != "" {
		status = msg.ID + ": " + status
	}
	if msg.Progress != "" {
		status += " " + msg.Progress
	}
	return msg.Status, strings.TrimSpace(status), nil
}

var (
	containerID    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	imageRef       = regexp.MustCompile(`^(?:[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*(?::[0-9]{1,5})?/)?[a-z0-9]+(?:(?:[._/]|__|-+)[a-z0-9]+)*(?::[\w][\w.-]{0,127})?(?:@sha256:[a-f0-9]{64})?$`)
	ErrContainerID = errors.New("无效的容器 ID 或名称")
	ErrImageRef    = errors.New("无效的镜像名称、标签或摘要")
)

func ValidateContainerID(id string) error {
	if !containerID.MatchString(id) || strings.Contains(id, "..") {
		return ErrContainerID
	}
	return nil
}

func ValidateImageRef(ref string) error {
	if len(ref) > 512 || strings.HasPrefix(ref, "-") || !imageRef.MatchString(ref) {
		return ErrImageRef
	}
	return nil
}

var (
	ErrInvalidInput = errors.New("参数错误")
	envKey          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	volumeNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
)

func invalid(msg string) error { return fmt.Errorf("%w：%s", ErrInvalidInput, msg) }

func BuildContainerCreateBody(req CreateContainerRequest) (map[string]any, error) {
	if err := ValidateImageRef(req.Image); err != nil {
		return nil, err
	}
	if req.Name != "" && (len(req.Name) < 2 || ValidateContainerID(req.Name) != nil) {
		return nil, ErrContainerID
	}
	if req.Network != "" && ValidateContainerID(req.Network) != nil {
		return nil, invalid("网络名称无效")
	}
	switch req.RestartPolicy {
	case "", "no", "always", "unless-stopped", "on-failure":
	default:
		return nil, invalid("重启策略无效")
	}
	for _, pair := range req.Env {
		k, _, ok := strings.Cut(pair, "=")
		if !ok || !envKey.MatchString(k) || strings.ContainsRune(pair, 0) {
			return nil, invalid("环境变量必须为 KEY=VALUE")
		}
	}
	for _, arg := range req.Cmd {
		if strings.ContainsRune(arg, 0) {
			return nil, invalid("启动命令包含非法字符")
		}
	}
	exposed := make(map[string]struct{})
	bindings := make(map[string][]map[string]string)
	for _, p := range req.Ports {
		if p.HostIP == "" {
			p.HostIP = "127.0.0.1"
		}
		if addr, err := netip.ParseAddr(p.HostIP); err != nil || addr.Zone() != "" {
			return nil, invalid("宿主机 IP 无效")
		}
		if p.Protocol == "" {
			p.Protocol = "tcp"
		}
		if p.HostPort == 0 || p.ContainerPort == 0 || (p.Protocol != "tcp" && p.Protocol != "udp" && p.Protocol != "sctp") {
			return nil, invalid("端口或协议无效")
		}
		key := fmt.Sprintf("%d/%s", p.ContainerPort, p.Protocol)
		exposed[key] = struct{}{}
		bindings[key] = append(bindings[key], map[string]string{"HostIp": p.HostIP, "HostPort": strconv.Itoa(int(p.HostPort))})
	}
	var binds []string
	for _, v := range req.Volumes {
		hostOK := path.IsAbs(v.HostPath) || volumeNameRe.MatchString(v.HostPath)
		if !hostOK || !path.IsAbs(v.ContainerPath) || strings.ContainsAny(v.HostPath+v.ContainerPath, ":\x00") {
			return nil, invalid("挂载源必须为绝对路径或合法卷名，容器路径必须为绝对路径且不能包含冒号")
		}
		bind := v.HostPath + ":" + v.ContainerPath
		if v.ReadOnly {
			bind += ":ro"
		}
		binds = append(binds, bind)
	}
	host := map[string]any{"PortBindings": bindings, "Binds": binds, "RestartPolicy": map[string]string{"Name": req.RestartPolicy}}
	if req.Network != "" {
		host["NetworkMode"] = req.Network
	}
	body := map[string]any{"Image": req.Image, "ExposedPorts": exposed, "HostConfig": host, "Env": req.Env}
	if len(req.Cmd) > 0 {
		body["Cmd"] = req.Cmd
	}
	return body, nil
}

type ContainerInspectMeta struct {
	Labels     map[string]string
	User       string
	WorkingDir string
	Entrypoint []string
}

func ParseContainerInspect(raw []byte) (ContainerEditConfig, ContainerInspectMeta, error) {
	var data struct {
		ID    string
		Name  string
		State struct {
			Running bool
		}
		Config struct {
			Image      string
			Env        []string
			Cmd        []string
			Entrypoint []string
			User       string
			WorkingDir string
			Labels     map[string]string
		}
		HostConfig struct {
			Binds         []string
			NetworkMode   string
			RestartPolicy struct {
				Name string
			}
			PortBindings map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			}
		}
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return ContainerEditConfig{}, ContainerInspectMeta{}, fmt.Errorf("解析容器详情失败: %w", err)
	}

	ports := []PortMapping{}
	portKeys := make([]string, 0, len(data.HostConfig.PortBindings))
	for k := range data.HostConfig.PortBindings {
		portKeys = append(portKeys, k)
	}
	sort.Strings(portKeys)
	for _, key := range portKeys {
		portStr, proto, _ := strings.Cut(key, "/")
		cp, err := strconv.ParseUint(portStr, 10, 16)
		if err != nil || cp == 0 {
			continue
		}
		if proto == "" {
			proto = "tcp"
		}
		for _, b := range data.HostConfig.PortBindings[key] {
			hp, err := strconv.ParseUint(strings.TrimSpace(b.HostPort), 10, 16)
			if err != nil || hp == 0 {
				continue
			}
			hostIP := strings.TrimSpace(b.HostIP)
			if hostIP == "" {
				hostIP = "0.0.0.0"
			}
			ports = append(ports, PortMapping{
				HostIP:        hostIP,
				HostPort:      uint16(hp),
				ContainerPort: uint16(cp),
				Protocol:      proto,
			})
		}
	}

	volumes := []VolumeMount{}
	for _, bind := range data.HostConfig.Binds {
		parts := strings.Split(bind, ":")
		if len(parts) < 2 {
			continue
		}
		ro := false
		if len(parts) >= 3 {
			for _, mode := range strings.Split(parts[2], ",") {
				if mode == "ro" {
					ro = true
				}
			}
		}
		volumes = append(volumes, VolumeMount{
			HostPath:      parts[0],
			ContainerPath: parts[1],
			ReadOnly:      ro,
		})
	}

	restart := data.HostConfig.RestartPolicy.Name
	switch restart {
	case "no", "always", "unless-stopped", "on-failure":
	default:
		restart = "no"
	}

	network := data.HostConfig.NetworkMode
	if network == "default" {
		network = ""
	}

	cfg := ContainerEditConfig{
		ID:             data.ID,
		Name:           strings.TrimPrefix(data.Name, "/"),
		Image:          data.Config.Image,
		Ports:          ports,
		Volumes:        volumes,
		Env:            data.Config.Env,
		Network:        network,
		RestartPolicy:  restart,
		Cmd:            data.Config.Cmd,
		ComposeProject: data.Config.Labels["com.docker.compose.project"],
		Running:        data.State.Running,
	}
	if cfg.Env == nil {
		cfg.Env = []string{}
	}
	meta := ContainerInspectMeta{
		Labels:     data.Config.Labels,
		User:       data.Config.User,
		WorkingDir: data.Config.WorkingDir,
		Entrypoint: data.Config.Entrypoint,
	}
	return cfg, meta, nil
}
