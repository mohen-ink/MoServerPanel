package docker

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
)

func TestDemuxDockerLogs(t *testing.T) {
	frame := func(stream byte, text string) string {
		header := make([]byte, 8)
		header[0] = stream
		binary.BigEndian.PutUint32(header[4:], uint32(len(text)))
		return string(header) + text
	}
	big := strings.Repeat("测试", 100)
	for raw, want := range map[string]string{
		frame(1, "out\n") + frame(2, "err\n") + frame(1, "") + frame(1, big): "out\nerr\n" + big,
		"tty\r\n": "tty\r\n", "": "", frame(1, "foo")[:9]: frame(1, "foo")[:9],
		"\x01\x00\x00x\x00\x00\x00\x00": "\x01\x00\x00x\x00\x00\x00\x00",
	} {
		if got := DemuxDockerLogs([]byte(raw)); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestCalcCPUAndMemory(t *testing.T) {
	var curr cpuMemSample
	err := json.Unmarshal([]byte(`{"cpu_stats":{"cpu_usage":{"total_usage":130,"percpu_usage":[60,70]},"system_cpu_usage":300,"online_cpus":4},"memory_stats":{"usage":120,"limit":200,"stats":{"cache":40,"inactive_file":20}}}`), &curr)
	if err != nil {
		t.Fatal(err)
	}
	prev := curr
	prev.CPU.Usage.Total = 100
	prev.CPU.System = 200
	got := CalcCPUAndMemory(prev, curr)
	if got.CPUPercent == nil || *got.CPUPercent != 120 || got.MemUsed != 100 || got.MemLimit != 200 || got.MemPercent != 50 {
		t.Fatal(got)
	}
	curr.CPU.Online = 0
	delete(curr.Memory.Stats, "inactive_file")
	got = CalcCPUAndMemory(prev, curr)
	if *got.CPUPercent != 60 || got.MemUsed != 80 {
		t.Fatal(got)
	}
	curr.Memory.Stats["total_inactive_file"] = 15
	curr.Memory.Limit = 0
	got = CalcCPUAndMemory(curr, curr)
	if got.CPUPercent != nil || got.MemPercent != 0 || got.MemUsed != 105 {
		t.Fatal(got)
	}
	curr.Memory.Stats = map[string]uint64{"cache": 999}
	curr.CPU.Usage.Total = 1
	got = CalcCPUAndMemory(prev, curr)
	if got.CPUPercent != nil || got.MemUsed != 120 {
		t.Fatal(got)
	}
	if CalcCPUAndMemory(cpuMemSample{}, curr).CPUPercent != nil {
		t.Fatal("first sample")
	}
}

func TestFormatPorts(t *testing.T) {
	ports := FormatPorts([]enginePort{{"", 80, 8080, "TCP"}, {"0.0.0.0", 80, 8080, "tcp"}, {"0:0:0:0:0:0:0:0", 80, 8080, "tcp"}, {"", 53, 0, "udp"}, {}})
	if len(ports) != 3 || ports[0] != (PortMapping{"0.0.0.0", 8080, 80, "tcp"}) || ports[1].HostIP != "::" || ports[2].Protocol != "udp" {
		t.Fatal(ports)
	}
}

func TestPullStream(t *testing.T) {
	stage, status, err := ParsePullStreamLine([]byte(`{"status":"Downloading","id":"ab","progress":"1/2"}`))
	if err != nil || stage != "Downloading" || status != "ab: Downloading 1/2" {
		t.Fatal(stage, status, err)
	}
	for raw, want := range map[string]string{`{"error":"denied"}`: "denied", `{"errorDetail":{"message":"timeout"},"error":"other"}`: "timeout", "{": ""} {
		if _, _, err := ParsePullStreamLine([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatal(raw, err)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, id := range []string{"abc123", "my_db-1.2", strings.Repeat("a", 64)} {
		if err := ValidateContainerID(id); err != nil {
			t.Error(id, err)
		}
	}
	for _, ref := range []string{"nginx", "nginx:alpine", "localhost:5000/team/app:v1.2-RC", "ghcr.io/org/project/app@sha256:" + strings.Repeat("f", 64), "sha256:" + strings.Repeat("1", 64)} {
		if err := ValidateImageRef(ref); err != nil {
			t.Error(ref, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "../a", "/x", "--opt", "a%2Fb", "a\\b", "a?force=1", "a#b", "a\n", "x y", "x/../y", "x//y", "x;id"} {
		if ValidateContainerID(bad) == nil || ValidateImageRef(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if ValidateContainerID("a/b") == nil || ValidateImageRef("x:") == nil || ValidateImageRef("https://host/name") == nil || ValidateImageRef("--flag/name") == nil {
		t.Fatal("invalid identifier")
	}
}

func TestBuildContainerCreateBody(t *testing.T) {
	req := CreateContainerRequest{
		Name: "demo-1", Image: "example/api:1", Network: "backend", RestartPolicy: "unless-stopped",
		Ports:   []PortMapping{{HostPort: 8080, ContainerPort: 80}, {HostIP: "::1", HostPort: 8081, ContainerPort: 80}, {HostPort: 1053, ContainerPort: 53, Protocol: "udp"}},
		Volumes: []VolumeMount{{"/srv/data", "/data", true}, {"/srv/out", "/out", false}},
		Env:     []string{"KEY=a=b", "EMPTY="}, Cmd: []string{"serve", "--debug"},
	}
	body, err := BuildContainerCreateBody(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(body)
	for _, want := range []string{
		`"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"},{"HostIp":"::1","HostPort":"8081"}]`,
		`"53/udp":{}`, `"Binds":["/srv/data:/data:ro","/srv/out:/out"]`,
		`"RestartPolicy":{"Name":"unless-stopped"}`, `"NetworkMode":"backend"`, `"Cmd":["serve","--debug"]`, `"Env":["KEY=a=b","EMPTY="]`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s missing %s", data, want)
		}
	}
	for _, policy := range []string{"", "no", "always", "on-failure"} {
		body, err := BuildContainerCreateBody(CreateContainerRequest{Image: "alpine", RestartPolicy: policy})
		if err != nil || body["Cmd"] != nil {
			t.Fatal(body, err)
		}
	}
	for _, bad := range []CreateContainerRequest{
		{}, {Image: "-bad"}, {Image: "app", Name: "../bad"}, {Image: "app", Network: "a/b"},
		{Image: "app", RestartPolicy: "sometimes"}, {Image: "app", Env: []string{"NO_VALUE"}},
		{Image: "app", Env: []string{"=no-key"}}, {Image: "app", Ports: []PortMapping{{}}},
		{Image: "app", Ports: []PortMapping{{"abc", 1, 2, "tcp"}}}, {Image: "app", Ports: []PortMapping{{"", 1, 2, "http"}}},
		{Image: "app", Volumes: []VolumeMount{{"./rel", "/data", false}}}, {Image: "app", Volumes: []VolumeMount{{"a/b", "/data", false}}}, {Image: "app", Volumes: []VolumeMount{{"/src", "rel", false}}},
	} {
		if _, err := BuildContainerCreateBody(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if _, err := BuildContainerCreateBody(CreateContainerRequest{
		Image:   "mysql:8",
		Volumes: []VolumeMount{{HostPath: "mysql_data", ContainerPath: "/var/lib/mysql"}},
	}); err != nil {
		t.Fatalf("expected named volume to be accepted: %v", err)
	}
}

func TestParseContainerInspect(t *testing.T) {
	raw := `{
		"Id": "` + strings.Repeat("a", 64) + `",
		"Name": "/demo-web",
		"State": {"Running": true},
		"Config": {
			"Image": "nginx:alpine",
			"Env": ["TZ=Asia/Shanghai"],
			"Cmd": ["nginx", "-g", "daemon off;"],
			"User": "0:0",
			"WorkingDir": "/app",
			"Labels": {"com.docker.compose.project": "webstack"}
		},
		"HostConfig": {
			"Binds": ["/srv/html:/usr/share/nginx/html:ro", "cache_vol:/var/cache/nginx"],
			"NetworkMode": "1panel-network",
			"RestartPolicy": {"Name": "always"},
			"PortBindings": {
				"80/tcp": [{"HostIp": "", "HostPort": "8080"}],
				"443/tcp": [{"HostIp": "127.0.0.1", "HostPort": "8443"}]
			}
		}
	}`
	cfg, meta, err := ParseContainerInspect([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "demo-web" || cfg.Image != "nginx:alpine" || !cfg.Running || cfg.Network != "1panel-network" || cfg.RestartPolicy != "always" || cfg.ComposeProject != "webstack" {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if len(cfg.Ports) != 2 || cfg.Ports[0].HostIP != "127.0.0.1" || cfg.Ports[1].HostIP != "0.0.0.0" {
		t.Fatalf("unexpected ports: %+v", cfg.Ports)
	}
	if len(cfg.Volumes) != 2 || !cfg.Volumes[0].ReadOnly || cfg.Volumes[1].HostPath != "cache_vol" {
		t.Fatalf("unexpected volumes: %+v", cfg.Volumes)
	}
	if meta.User != "0:0" || meta.WorkingDir != "/app" || meta.Labels["com.docker.compose.project"] != "webstack" {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}
