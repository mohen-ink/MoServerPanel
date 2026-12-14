package docker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const AppsDir = "/opt/moserverpanel/apps"

type ComposeProject struct {
	Name        string   `json:"name"`
	Status      string   `json:"status"`
	Running     int      `json:"running"`
	Total       int      `json:"total"`
	ConfigFiles []string `json:"configFiles"`
	WorkDir     string   `json:"workDir"`
	Managed     bool     `json:"managed"`
	Adopted     bool     `json:"adopted"`
}

type ComposeFiles struct {
	Name        string `json:"name"`
	Managed     bool   `json:"managed"`
	WorkDir     string `json:"workDir"`
	ConfigFile  string `json:"configFile"`
	ComposeYaml string `json:"composeYaml"`
	EnvText     string `json:"envText"`
}

var (
	composeName        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	composeStatus      = regexp.MustCompile(`([a-zA-Z]+)\s*\(([0-9]+)\)`)
	ErrComposeNotFound = errors.New("未找到 Compose 项目")
	ErrComposeExists   = errors.New("项目或目录已存在")
	ErrComposeAccess   = errors.New("不允许操作该 Compose 项目或配置路径")
)

func ValidateComposeName(name string) error {
	if !composeName.MatchString(name) {
		return invalid("项目名限 1–63 位小写字母、数字、下划线或短横线，须以字母或数字开头")
	}
	return nil
}

func ValidateComposeAction(action string) error {
	switch action {
	case "up", "pull_up", "restart", "down":
		return nil
	}
	return invalid("不支持的 Compose 操作")
}

type composeRow struct {
	Name, Status string
	ConfigFiles  json.RawMessage
}

func ParseComposeLS(data []byte) ([]ComposeProject, error) {
	data = bytes.TrimSpace(data)
	var rows []composeRow
	if bytes.HasPrefix(data, []byte("[")) {
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, err
		}
	} else {
		dec := json.NewDecoder(bytes.NewReader(data))
		for {
			var row composeRow
			err := dec.Decode(&row)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
	}
	items := make([]ComposeProject, 0, len(rows))
	for _, row := range rows {
		if ValidateComposeName(row.Name) != nil {
			continue
		}
		p := ComposeProject{Name: row.Name, Status: row.Status, ConfigFiles: []string{}}
		for _, match := range composeStatus.FindAllStringSubmatch(row.Status, -1) {
			n, _ := strconv.Atoi(match[2])
			if strings.EqualFold(match[1], "running") {
				p.Running += n
			}
			p.Total += n
		}
		if len(row.ConfigFiles) > 0 {
			var files []string
			if row.ConfigFiles[0] == '"' {
				var list string
				if err := json.Unmarshal(row.ConfigFiles, &list); err != nil {
					return nil, err
				}
				files = strings.Split(list, ",")
			} else if err := json.Unmarshal(row.ConfigFiles, &files); err != nil {
				return nil, err
			}
			for _, f := range files {
				if f = strings.TrimSpace(f); f != "" {
					p.ConfigFiles = append(p.ConfigFiles, f)
				}
			}
		}
		if len(p.ConfigFiles) > 0 {
			p.WorkDir = path.Dir(p.ConfigFiles[0])
			p.Managed = p.WorkDir == path.Join(AppsDir, p.Name)
		}
		items = append(items, p)
	}
	return items, nil
}

// A live project takes precedence, including when an external project shares a local name.
func MergeComposeProjects(discovered, local []ComposeProject) []ComposeProject {
	byName := make(map[string]ComposeProject)
	for _, p := range local {
		byName[p.Name] = p
	}
	for _, p := range discovered {
		byName[p.Name] = p
	}
	items := make([]ComposeProject, 0, len(byName))
	for _, p := range byName {
		items = append(items, p)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}
