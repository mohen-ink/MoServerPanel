package fleet

import (
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const (
	ProtocolVersion  = 1
	sampleInterval   = 5 * time.Second
	staleAfter       = 15 * time.Second
	offlineAfter     = 45 * time.Second
	handshakeTimeout = 15 * time.Second
)

type Identity = config.FleetIdentity

type hello struct {
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocolVersion"`
	NodeID          string `json:"nodeId"`
	HubID           string `json:"hubId"`
	InstanceID      string `json:"instanceId"`
	OS              string `json:"os"`
	Platform        string `json:"platform"`
	Arch            string `json:"arch"`
	PanelVersion    string `json:"panelVersion"`
	ManagedOnly     bool   `json:"managedOnly"`
}

type NodeSnapshot struct {
	sysinfo.Overview
	PanelVersion string `json:"panelVersion"`
	ManagedOnly  bool   `json:"managedOnly"`
}

type snapshotMessage struct {
	Type     string        `json:"type"`
	Snapshot *NodeSnapshot `json:"snapshot"`
}

type EnrollmentRequest struct {
	Token       string `json:"token"`
	Name        string `json:"name"`
	ManagedOnly bool   `json:"managedOnly"`
}

type EnrollmentResult struct {
	Identity
	ManagedOnly bool `json:"managedOnly"`
}
