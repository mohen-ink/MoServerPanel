package netproxy

import (
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func resolveSystemProxy(req *http.Request) (*url.URL, error) {
	if req != nil && req.URL != nil && isLoopbackHost(req.URL.Hostname()) {
		return nil, nil
	}
	enabled, server, override := readWindowsProxyRegistry()
	if !enabled || server == "" || (req != nil && req.URL != nil && ShouldBypassWindowsProxy(req.URL.Hostname(), override)) {
		return nil, nil
	}
	scheme := "https"
	if req != nil && req.URL != nil && req.URL.Scheme != "" {
		scheme = req.URL.Scheme
	}
	u, err := ParseWindowsProxyServer(server, scheme)
	if err != nil {
		return nil, nil
	}
	return u, nil
}

func detectSystemProxy() (string, string) {
	enabled, server, _ := readWindowsProxyRegistry()
	if !enabled || server == "" {
		return "", ""
	}
	if u, err := ParseWindowsProxyServer(server, "https"); err == nil && u != nil {
		return u.String(), "windows"
	}
	return server, "windows"
}

func readWindowsProxyRegistry() (bool, string, string) {
	key, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return false, "", ""
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return false, "", ""
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return false, "", ""
	}
	override, _, _ := key.GetStringValue("ProxyOverride")
	return true, strings.TrimSpace(server), strings.TrimSpace(override)
}
