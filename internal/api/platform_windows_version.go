//go:build windows

package api

import "github.com/shirou/gopsutil/v4/host"

func hostPlatform() (string, error) {
	name, _, version, err := host.PlatformInformation()
	return name + " " + version, err
}
