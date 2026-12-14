package config

import "time"

type FleetConfig struct {
	Mode        string `json:"mode"`
	InstanceID  string `json:"instanceId"`
	PublicURL   string `json:"publicUrl,omitempty"`
	HubURL      string `json:"hubUrl,omitempty"`
	ManagedOnly bool   `json:"managedOnly"`
}

func (f FleetConfig) IsManagedOnly() bool { return f.Mode == "agent" && f.ManagedOnly }

type FleetNode struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Remark       string    `json:"remark"`
	SecretHash   string    `json:"secretHash,omitempty"`
	Revoked      bool      `json:"revoked"`
	ManagedOnly  bool      `json:"managedOnly"`
	OS           string    `json:"os"`
	Platform     string    `json:"platform"`
	Arch         string    `json:"arch"`
	PanelVersion string    `json:"panelVersion"`
	CreatedAt    time.Time `json:"createdAt"`
	LastSeen     time.Time `json:"lastSeen,omitzero"`
}

type FleetEnrollment struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	TokenHash   string    `json:"tokenHash"`
	ManagedOnly bool      `json:"managedOnly"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Used        bool      `json:"used"`
	CreatedAt   time.Time `json:"createdAt"`
}

type FleetRecords struct {
	Nodes       []FleetNode       `json:"nodes"`
	Enrollments []FleetEnrollment `json:"enrollments"`
}

type FleetIdentity struct {
	NodeID     string `json:"nodeId"`
	HubID      string `json:"hubId"`
	NodeSecret string `json:"nodeSecret"`
	Name       string `json:"name"`
}
