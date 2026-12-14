package docker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func (m *Manager) ListImages(ctx context.Context) ([]ImageInfo, error) {
	images := []ImageInfo{}
	if err := m.call(ctx, "GET", "/images/json", &images); err != nil {
		return nil, err
	}
	containers, err := m.containers(ctx, true)
	if err != nil {
		return nil, err
	}
	used := make(map[string]bool)
	for _, c := range containers {
		used[c.ImageID] = true
	}
	for i := range images {
		images[i].InUse = used[images[i].ID]
		if images[i].RepoTags == nil {
			images[i].RepoTags = []string{}
		}
	}
	return images, nil
}

// Without a tag or digest the Engine would pull every tag in the repository.
func PullRef(ref string) string {
	if !strings.Contains(ref, "@") && strings.LastIndex(ref, ":") <= strings.LastIndex(ref, "/") {
		return ref + ":latest"
	}
	return ref
}

func (m *Manager) PullImage(ctx context.Context, ref string, rec *jobs.Recorder) error {
	if err := ValidateImageRef(ref); err != nil {
		return err
	}
	resp, err := m.do(ctx, m.stream, "POST", "/images/create?fromImage="+url.QueryEscape(PullRef(ref)), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(nil, 1<<20)
	received := false
	for scanner.Scan() {
		stage, status, err := ParsePullStreamLine(scanner.Bytes())
		if err != nil {
			rec.Log(err.Error())
			return err
		}
		if stage != "" {
			rec.SetStage(stage)
		}
		if status != "" {
			received = true
			rec.Log(status)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !received {
		return errors.New("Docker 未返回拉取结果")
	}
	return nil
}

func (m *Manager) RemoveImage(ctx context.Context, id string, force bool) error {
	if err := ValidateImageRef(id); err != nil {
		return err
	}
	return m.call(ctx, "DELETE", fmt.Sprintf("/images/%s?force=%t", url.PathEscape(id), force), nil)
}

func (m *Manager) PruneImages(ctx context.Context) (PruneResult, error) {
	var response struct {
		ImagesDeleted  []struct{ Deleted string }
		SpaceReclaimed uint64
	}
	err := m.call(ctx, "POST", "/images/prune", &response)
	result := PruneResult{SpaceReclaimed: response.SpaceReclaimed}
	for _, item := range response.ImagesDeleted {
		if item.Deleted != "" {
			result.Deleted++
		}
	}
	return result, err
}
