//go:build !windows

package sysinfo

import "os"

func IsElevated() bool { return os.Geteuid() == 0 }
