package docker

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAndMergeDaemonConfigPreservesUnknownFields(t *testing.T) {
	orig := `{
  "data-root": "/mnt/docker",
  "live-restore": true,
  "registry-mirrors": [
    "https://docker.1ms.run"
  ],
  "proxies": {
    "http-proxy": "http://127.0.0.1:10808",
    "https-proxy": "http://127.0.0.1:10808",
    "no-proxy": "localhost,127.0.0.1",
    "custom-extra": "keep-me"
  }
}`
	view, err := ParseDaemonConfig([]byte(orig))
	if err != nil {
		t.Fatalf("ParseDaemonConfig failed: %v", err)
	}
	if len(view.RegistryMirrors) != 1 || view.RegistryMirrors[0] != "https://docker.1ms.run" {
		t.Fatalf("unexpected mirrors: %+v", view.RegistryMirrors)
	}
	if view.HTTPProxy != "http://127.0.0.1:10808" || view.NoProxy != "localhost,127.0.0.1" {
		t.Fatalf("unexpected proxy view: %+v", view)
	}

	merged, err := MergeDaemonConfig([]byte(orig), DaemonConfigView{
		RegistryMirrors: []string{"https://mirror.example.com/", "https://mirror.example.com"},
		HTTPProxy:       "",
		HTTPSProxy:      "",
		NoProxy:         "localhost",
	})
	if err != nil {
		t.Fatalf("MergeDaemonConfig failed: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(merged, &obj); err != nil {
		t.Fatalf("merged json invalid: %v", err)
	}
	if obj["data-root"] != "/mnt/docker" || obj["live-restore"] != true {
		t.Fatalf("lost unknown top-level fields: %v", obj)
	}
	proxies, ok := obj["proxies"].(map[string]any)
	if !ok || proxies["custom-extra"] != "keep-me" || proxies["http-proxy"] != nil || proxies["no-proxy"] != nil {
		t.Fatalf("unexpected proxies after clear: %v", obj["proxies"])
	}
	reView, err := ParseDaemonConfig(merged)
	if err != nil || len(reView.RegistryMirrors) != 1 || reView.RegistryMirrors[0] != "https://mirror.example.com" {
		t.Fatalf("re-parse failed: %v %+v", err, reView)
	}
}

func TestMergeDaemonConfigRejectsBrokenJSONAndBadInputs(t *testing.T) {
	if _, err := MergeDaemonConfig([]byte("{broken"), DaemonConfigView{}); err == nil {
		t.Fatal("expected broken json error")
	}
	if _, err := MergeDaemonConfig(nil, DaemonConfigView{RegistryMirrors: []string{"ftp://bad"}}); err == nil {
		t.Fatal("expected invalid mirror scheme error")
	}
	if _, err := MergeDaemonConfig(nil, DaemonConfigView{HTTPProxy: "ftp://bad:123"}); err == nil {
		t.Fatal("expected invalid proxy scheme error")
	}
	merged, err := MergeDaemonConfig(nil, DaemonConfigView{})
	if err != nil {
		t.Fatalf("empty merge failed: %v", err)
	}
	if strings.TrimSpace(string(merged)) != "{}" {
		t.Fatalf("expected {}, got %s", string(merged))
	}
}

func TestAPTProxyConfigAndRedaction(t *testing.T) {
	conf, converted, err := APTProxyConfig("socks5://user:secret@127.0.0.1:10808")
	if err != nil {
		t.Fatalf("APTProxyConfig failed: %v", err)
	}
	if !converted {
		t.Fatal("expected socks5 -> socks5h conversion")
	}
	if !strings.Contains(conf, `Acquire::http::Proxy "socks5h://user:secret@127.0.0.1:10808";`) {
		t.Fatalf("unexpected apt conf: %s", conf)
	}
	redacted := RedactProxyURL("http://admin:p@ss@127.0.0.1:7897")
	if strings.Contains(redacted, "admin") || strings.Contains(redacted, "p@ss") {
		t.Fatalf("credentials leaked: %s", redacted)
	}
}

func TestInstallValidationAndParsers(t *testing.T) {
	if got := ParseDockerMajorVersion("29.3.0"); got != 29 {
		t.Fatalf("got %d", got)
	}
	if got := ParseDockerMajorVersion("20.10.24"); got != 20 {
		t.Fatalf("got %d", got)
	}
	id, codename := ParseOSRelease("PRETTY_NAME=\"Debian GNU/Linux 12\"\nID=debian\nVERSION_CODENAME=bookworm\n")
	if id != "debian" || codename != "bookworm" {
		t.Fatalf("got %q %q", id, codename)
	}
	customCfg, mirrorFlag := InspectDockerExecFlags("/usr/bin/dockerd -H fd:// --config-file=/etc/custom.json --registry-mirror=https://x")
	if !customCfg || !mirrorFlag {
		t.Fatalf("expected both flags true")
	}
	if _, err := ValidateInstallRequest(InstallDockerRequest{Mirror: "evil"}); err == nil {
		t.Fatal("expected unknown mirror error")
	}
	if _, err := ValidateInstallRequest(InstallDockerRequest{Mirror: "aliyun", ProxyMode: "custom"}); err == nil {
		t.Fatal("expected missing custom proxy url error")
	}
	req, err := ValidateInstallRequest(InstallDockerRequest{
		Mirror: "tuna", ProxyMode: "custom", ProxyURL: "127.0.0.1:7897",
		RegistryMirrors: []string{"https://docker.1ms.run/"},
	})
	if err != nil || req.ProxyURL != "http://127.0.0.1:7897" || req.RegistryMirrors[0] != "https://docker.1ms.run" {
		t.Fatalf("unexpected validated req: %+v err=%v", req, err)
	}
}
