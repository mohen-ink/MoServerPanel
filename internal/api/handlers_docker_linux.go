package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/docker"
	"github.com/mohen-ink/MoServerPanel/internal/jobs"
	"github.com/mohen-ink/MoServerPanel/internal/netproxy"
	"github.com/mohen-ink/MoServerPanel/internal/pty"
)

func (s *Server) registerDockerRoutes() {
	handle := func(pattern string, fn http.HandlerFunc) { s.mux.Handle(pattern, s.requireAuth(fn)) }
	handle("GET /api/docker/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.dockerMgr.Status(r.Context()))
	})
	handle("POST /api/docker/service/start", func(w http.ResponseWriter, r *http.Request) {
		dockerResponse(w, nil, s.dockerMgr.StartService(r.Context()))
	})
	handle("POST /api/docker/install", s.installDocker)
	handle("GET /api/docker/daemon", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.dockerMgr.GetDaemonConfig(r.Context(), s.nodePanelProxyURL()))
	})
	handle("PUT /api/docker/daemon", func(w http.ResponseWriter, r *http.Request) {
		var req docker.DaemonConfigUpdate
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请求参数格式错误")
			return
		}
		state, err := s.dockerMgr.SaveDaemonConfig(r.Context(), req, s.nodePanelProxyURL())
		dockerResponse(w, state, err)
	})
	handle("GET /api/docker/containers", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.dockerMgr.ListContainers(r.Context(), true)
		dockerResponse(w, map[string]any{"items": items}, err)
	})
	handle("GET /api/docker/containers/{id}/exec/ws", func(w http.ResponseWriter, r *http.Request) {
		serveTerminal(w, r, func(cols, rows int) (pty.Terminal, error) {
			cmd, err := s.dockerMgr.ExecCommand(r.Context(), r.PathValue("id"), r.URL.Query().Get("shell"))
			if err != nil {
				return nil, err
			}
			return pty.StartCommand(cmd, cols, rows)
		})
	})
	handle("GET /api/docker/networks", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.dockerMgr.ListNetworks(r.Context())
		dockerResponse(w, map[string]any{"items": items}, err)
	})
	handle("POST /api/docker/containers", func(w http.ResponseWriter, r *http.Request) {
		var req docker.CreateContainerRequest
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请检查请求格式和端口范围")
			return
		}
		id, err := s.dockerMgr.CreateContainer(r.Context(), req)
		dockerResponse(w, map[string]string{"id": id}, err)
	})
	handle("GET /api/docker/containers/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		cfg, err := s.dockerMgr.InspectContainerConfig(r.Context(), r.PathValue("id"))
		dockerResponse(w, cfg, err)
	})
	handle("PUT /api/docker/containers/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req docker.CreateContainerRequest
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请检查请求格式和端口范围")
			return
		}
		id, err := s.dockerMgr.RecreateContainer(r.Context(), r.PathValue("id"), req)
		dockerResponse(w, map[string]string{"id": id}, err)
	})
	handle("GET /api/docker/compose", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.dockerMgr.ListCompose(r.Context())
		dockerResponse(w, map[string]any{"items": items, "appsDir": docker.AppsDir}, err)
	})
	handle("GET /api/docker/compose/{name}/files", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files, err := s.dockerMgr.ReadCompose(r.Context(), r.PathValue("name"))
		dockerResponse(w, files, err)
	})
	handle("POST /api/docker/compose", s.createCompose)
	handle("PUT /api/docker/compose/{name}/files", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ComposeYaml, EnvText string
			Adopt                bool
		}
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请求参数格式错误")
			return
		}
		dockerResponse(w, nil, s.dockerMgr.SaveCompose(r.Context(), r.PathValue("name"), req.ComposeYaml, req.EnvText, req.Adopt))
	})
	handle("POST /api/docker/compose/{name}/action", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Action string }
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请求参数格式错误")
			return
		}
		job, err := s.startComposeJob(r.PathValue("name"), req.Action)
		if err != nil {
			dockerResponse(w, nil, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
	})
	handle("DELETE /api/docker/compose/{name}", func(w http.ResponseWriter, r *http.Request) {
		dockerResponse(w, nil, s.dockerMgr.DeleteManagedCompose(r.Context(), r.PathValue("name")))
	})
	for _, action := range []string{"start", "stop", "restart"} {
		handle("POST /api/docker/containers/{id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			dockerResponse(w, nil, s.dockerMgr.ContainerAction(r.Context(), r.PathValue("id"), action))
		})
	}
	handle("DELETE /api/docker/containers/{id}", func(w http.ResponseWriter, r *http.Request) {
		force, _ := strconv.ParseBool(r.URL.Query().Get("force"))
		dockerResponse(w, nil, s.dockerMgr.RemoveContainer(r.Context(), r.PathValue("id"), force))
	})
	handle("GET /api/docker/containers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tail, _ := strconv.Atoi(q.Get("tail"))
		timestamps, _ := strconv.ParseBool(q.Get("timestamps"))
		logs, err := s.dockerMgr.ContainerLogs(r.Context(), r.PathValue("id"), tail, timestamps)
		dockerResponse(w, map[string]string{"logs": logs}, err)
	})
	handle("GET /api/docker/images", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.dockerMgr.ListImages(r.Context())
		dockerResponse(w, map[string]any{"items": items}, err)
	})
	handle("POST /api/docker/images/pull", s.pullDockerImage)
	handle("DELETE /api/docker/images/{id}", func(w http.ResponseWriter, r *http.Request) {
		force, _ := strconv.ParseBool(r.URL.Query().Get("force"))
		dockerResponse(w, nil, s.dockerMgr.RemoveImage(r.Context(), r.PathValue("id"), force))
	})
	handle("POST /api/docker/images/prune", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.dockerMgr.PruneImages(r.Context())
		dockerResponse(w, result, err)
	})
}

func (s *Server) pullDockerImage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
	}
	if decodeJSON(r, &body) != nil {
		writeError(w, 400, "请求参数格式错误")
		return
	}
	ref := strings.TrimSpace(body.Ref)
	if err := docker.ValidateImageRef(ref); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	ref = docker.PullRef(ref)
	job, err := s.jobs.Start("docker_pull", "image:"+ref, "准备拉取", func(ctx context.Context, rec *jobs.Recorder) error {
		return s.dockerMgr.PullImage(ctx, ref, rec)
	})
	if err != nil {
		dockerResponse(w, nil, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func dockerResponse(w http.ResponseWriter, value any, err error) {
	if err != nil {
		code := http.StatusBadGateway
		var engine *docker.EngineError
		switch {
		case errors.Is(err, docker.ErrComposeAccess):
			code = http.StatusForbidden
		case errors.Is(err, docker.ErrComposeNotFound):
			code = http.StatusNotFound
		case errors.Is(err, jobs.ErrConflict), errors.Is(err, docker.ErrComposeExists), errors.Is(err, docker.ErrDaemonConflict):
			code = http.StatusConflict
		case errors.Is(err, docker.ErrInvalidInput), errors.Is(err, docker.ErrContainerID), errors.Is(err, docker.ErrImageRef):
			code = http.StatusBadRequest
		case errors.As(err, &engine) && engine.Code >= 400:
			code = engine.Code
		case errors.Is(err, context.DeadlineExceeded):
			code = http.StatusGatewayTimeout
		}
		writeError(w, code, err.Error())
		return
	}
	if value == nil {
		value = map[string]bool{"ok": true}
	}
	writeJSON(w, 200, value)
}

func (s *Server) startComposeJob(name, action string) (jobs.Job, error) {
	if err := docker.ValidateComposeName(name); err != nil {
		return jobs.Job{}, err
	}
	if err := docker.ValidateComposeAction(action); err != nil {
		return jobs.Job{}, err
	}
	return s.jobs.Start("docker_compose", "compose:"+name, "准备执行 "+action, func(ctx context.Context, rec *jobs.Recorder) error {
		return s.dockerMgr.RunComposeAction(ctx, name, action, rec)
	})
}

func (s *Server) createCompose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name, ComposeYaml, EnvText string
		StartNow                   bool
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "请求参数格式错误")
		return
	}
	project, err := s.dockerMgr.CreateCompose(r.Context(), req.Name, req.ComposeYaml, req.EnvText)
	if err != nil {
		dockerResponse(w, nil, err)
		return
	}
	if req.StartNow {
		job, err := s.startComposeJob(project.Name, "up")
		if err != nil {
			dockerResponse(w, nil, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"project": project, "job": job})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": project})
}

func (s *Server) nodePanelProxyURL() string {
	req, err := http.NewRequest(http.MethodGet, "https://download.docker.com/linux", nil)
	if err != nil {
		return ""
	}
	u, err := netproxy.ProxyFunc(func() config.ProxyConfig { return s.store.GetConfig().Proxy })(req)
	if err != nil || u == nil {
		return ""
	}
	return u.String()
}

func (s *Server) installDocker(w http.ResponseWriter, r *http.Request) {
	var raw docker.InstallDockerRequest
	if decodeJSON(r, &raw) != nil {
		writeError(w, 400, "请求参数格式错误")
		return
	}
	req, err := docker.ValidateInstallRequest(raw)
	if err != nil {
		dockerResponse(w, nil, err)
		return
	}
	panelProxy := s.nodePanelProxyURL()
	if req.ProxyMode == "panel" && panelProxy == "" {
		writeError(w, 400, "当前节点未配置或未检测到面板代理，请先在「面板设置」配置代理或改用自定义代理")
		return
	}
	job, err := s.jobs.Start("docker_install", "docker:install", "准备安装 Docker", func(ctx context.Context, rec *jobs.Recorder) error {
		return s.dockerMgr.InstallDocker(ctx, req, panelProxy, rec)
	})
	if err != nil {
		dockerResponse(w, nil, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}
