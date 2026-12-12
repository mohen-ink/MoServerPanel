//go:build !windows

package platformproc

import "os/exec"

func Configure(*exec.Cmd)         {}
func ConfigureDetached(*exec.Cmd) {}
