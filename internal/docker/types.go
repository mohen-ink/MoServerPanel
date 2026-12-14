package docker

type Status struct {
	Installed         bool   `json:"installed"`
	Running           bool   `json:"running"`
	CanStart          bool   `json:"canStart"`
	Version           string `json:"version,omitempty"`
	ComposeVersion    string `json:"composeVersion,omitempty"`
	Containers        int    `json:"containers"`
	RunningContainers int    `json:"runningContainers"`
	Images            int    `json:"images"`
	Diagnostic        string `json:"diagnostic,omitempty"`
}

type ContainerInfo struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Image  string        `json:"image"`
	State  string        `json:"state"`
	Status string        `json:"status"`
	Ports  []PortMapping `json:"ports"`
	*ContainerStats
}

type PortMapping struct {
	HostIP        string `json:"hostIp"`
	HostPort      uint16 `json:"hostPort"`
	ContainerPort uint16 `json:"containerPort"`
	Protocol      string `json:"protocol"`
}

type ContainerStats struct {
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	MemUsed    uint64   `json:"memUsed"`
	MemLimit   uint64   `json:"memLimit"`
	MemPercent float64  `json:"memPercent"`
}

type ImageInfo struct {
	ID       string   `json:"id"`
	RepoTags []string `json:"repoTags"`
	Size     int64    `json:"size"`
	Created  int64    `json:"created"`
	InUse    bool     `json:"inUse"`
}

type PruneResult struct {
	Deleted        int    `json:"deleted"`
	SpaceReclaimed uint64 `json:"spaceReclaimed"`
}

type NetworkInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Driver string `json:"driver"`
	Scope  string `json:"scope"`
}

type VolumeMount struct {
	HostPath      string `json:"hostPath"`
	ContainerPath string `json:"containerPath"`
	ReadOnly      bool   `json:"readOnly"`
}

type CreateContainerRequest struct {
	Name          string        `json:"name"`
	Image         string        `json:"image"`
	Ports         []PortMapping `json:"ports"`
	Volumes       []VolumeMount `json:"volumes"`
	Env           []string      `json:"env"`
	Network       string        `json:"network"`
	RestartPolicy string        `json:"restartPolicy"`
	Cmd           []string      `json:"cmd"`
}

type ContainerEditConfig struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Image          string        `json:"image"`
	Ports          []PortMapping `json:"ports"`
	Volumes        []VolumeMount `json:"volumes"`
	Env            []string      `json:"env"`
	Network        string        `json:"network"`
	RestartPolicy  string        `json:"restartPolicy"`
	Cmd            []string      `json:"cmd"`
	ComposeProject string        `json:"composeProject,omitempty"`
	Running        bool          `json:"running"`
}
