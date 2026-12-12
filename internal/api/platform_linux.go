//go:build linux

package api

import (
	"os"
	"strings"
)

func defaultListenAddr() string  { return "127.0.0.1" }
func platformFeatures() features { return features{Nginx: true, Certificates: true} }
func hostPlatform() (string, error) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\""), nil
		}
	}
	return "Linux", nil
}
