//go:build linux

package config

const panelBanSeconds = 900
const syncPanelBans = false
const defaultShell = "/bin/sh"
const defaultWorkDir = ""
const startNginx = false

func defaultListenAddr() string { return "127.0.0.1" }
