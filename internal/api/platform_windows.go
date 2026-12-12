package api

func defaultListenAddr() string { return "0.0.0.0" }

func platformFeatures() features {
	return features{Firewall: true, RDP: true, EmbeddedSSH: true, WebTerminal: true, Nginx: true, Certificates: true, SecurityAudit: true}
}
