package config

const panelBanSeconds = 0
const syncPanelBans = true
const defaultShell = "powershell"
const defaultWorkDir = `C:\ssh-tmp`
const startNginx = true

func defaultListenAddr() string { return "0.0.0.0" }
