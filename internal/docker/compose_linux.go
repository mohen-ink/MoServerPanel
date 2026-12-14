package docker

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func (m *Manager) lockProject(name string) (func(), error) {
	if err := ValidateComposeName(name); err != nil {
		return nil, err
	}
	if _, busy := m.composeBusy.LoadOrStore(name, true); busy {
		return nil, jobs.ErrConflict
	}
	return func() { m.composeBusy.Delete(name) }, nil
}

func checkDir(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return ErrComposeAccess
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if real != dir {
		return ErrComposeAccess
	}
	return nil
}

func localProjects(root string) ([]ComposeProject, error) {
	if err := checkDir(root); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var projects []ComposeProject
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || ValidateComposeName(name) != nil {
			continue
		}
		dir := filepath.Join(root, name)
		for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
			config := filepath.Join(dir, file)
			if info, err := os.Lstat(config); err == nil && info.Mode().IsRegular() {
				projects = append(projects, ComposeProject{Name: name, Managed: true, Status: "down", WorkDir: dir, ConfigFiles: []string{config}})
				break
			}
		}
	}
	return projects, nil
}

func (m *Manager) ListCompose(ctx context.Context) ([]ComposeProject, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json").Output()
	if err != nil {
		return nil, errors.New("无法列出编排，请检查 Docker 服务与 Compose 插件")
	}
	projects, err := ParseComposeLS(out)
	if err != nil {
		return nil, fmt.Errorf("解析 Compose 列表失败：%w", err)
	}
	for i, p := range projects {
		if !p.Managed && len(p.ConfigFiles) > 0 {
			saved, ok := m.adopted.Load(p.Name)
			projects[i].Adopted = ok && saved == p.ConfigFiles[0]
		}
	}
	local, err := localProjects(AppsDir)
	if err != nil {
		return nil, err
	}
	return MergeComposeProjects(projects, local), nil
}

// Only the daemon's file list or a direct child of AppsDir can identify a project.
func (m *Manager) findProject(ctx context.Context, name string) (ComposeProject, error) {
	if err := ValidateComposeName(name); err != nil {
		return ComposeProject{}, err
	}
	items, err := m.ListCompose(ctx)
	if err != nil {
		return ComposeProject{}, err
	}
	for _, p := range items {
		if p.Name == name {
			return p, nil
		}
	}
	return ComposeProject{}, ErrComposeNotFound
}

func openProject(p ComposeProject) (*os.Root, error) {
	if len(p.ConfigFiles) == 0 || checkDir(p.WorkDir) != nil {
		return nil, ErrComposeAccess
	}
	for _, file := range p.ConfigFiles {
		rel, err := filepath.Rel(p.WorkDir, file)
		if err != nil || !filepath.IsLocal(rel) || filepath.Clean(file) != file || checkDir(filepath.Dir(file)) != nil {
			return nil, ErrComposeAccess
		}
		if ext := filepath.Ext(file); ext != ".yaml" && ext != ".yml" {
			return nil, ErrComposeAccess
		}
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			return nil, ErrComposeAccess
		}
	}
	root, err := os.OpenRoot(p.WorkDir)
	if err != nil {
		return nil, err
	}
	info, err := root.Lstat(".env")
	if !errors.Is(err, os.ErrNotExist) && (err != nil || !info.Mode().IsRegular()) {
		root.Close()
		return nil, ErrComposeAccess
	}
	return root, nil
}

func (m *Manager) ReadCompose(ctx context.Context, name string) (ComposeFiles, error) {
	p, err := m.findProject(ctx, name)
	if err != nil {
		return ComposeFiles{}, err
	}
	root, err := openProject(p)
	if err != nil {
		return ComposeFiles{}, err
	}
	defer root.Close()
	yaml, err := root.ReadFile(filepath.Base(p.ConfigFiles[0]))
	if err != nil {
		return ComposeFiles{}, err
	}
	env, err := root.ReadFile(".env")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ComposeFiles{}, err
	}
	return ComposeFiles{p.Name, p.Managed, p.WorkDir, p.ConfigFiles[0], string(yaml), string(env)}, nil
}

func (m *Manager) CreateCompose(ctx context.Context, name, yaml, env string) (ComposeProject, error) {
	unlock, err := m.lockProject(name)
	if err != nil {
		return ComposeProject{}, err
	}
	defer unlock()
	if _, err = m.findProject(ctx, name); err == nil {
		return ComposeProject{}, ErrComposeExists
	} else if !errors.Is(err, ErrComposeNotFound) {
		return ComposeProject{}, err
	}
	// Check each parent before creating its child, including on the first install.
	for _, dir := range []string{"/opt", filepath.Dir(AppsDir), AppsDir} {
		if err = os.Mkdir(dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return ComposeProject{}, err
		}
		if err = checkDir(dir); err != nil {
			return ComposeProject{}, err
		}
	}
	dir := filepath.Join(AppsDir, name)
	if err = os.Mkdir(dir, 0755); errors.Is(err, os.ErrExist) {
		return ComposeProject{}, ErrComposeExists
	} else if err != nil {
		return ComposeProject{}, err
	}
	p := ComposeProject{Name: name, Managed: true, Status: "down", WorkDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}}
	root, err := os.OpenRoot(dir)
	if err == nil {
		err = saveFiles(ctx, root, p, yaml, env)
		root.Close()
	}
	if err != nil {
		_ = os.Remove(dir)
		return ComposeProject{}, err
	}
	return p, nil
}

func (m *Manager) SaveCompose(ctx context.Context, name, yaml, env string, adopt bool) error {
	unlock, err := m.lockProject(name)
	if err != nil {
		return err
	}
	defer unlock()
	p, err := m.findProject(ctx, name)
	if err != nil {
		return err
	}
	if !p.Managed && !adopt {
		return ErrComposeAccess
	}
	root, err := openProject(p)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := saveFiles(ctx, root, p, yaml, env); err != nil {
		return err
	}
	if !p.Managed {
		m.adopted.Store(p.Name, p.ConfigFiles[0])
	}
	return nil
}

func stageFile(root *os.Root, data []byte) (string, error) {
	name := ".msp-" + rand.Text()
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
		return "", err
	}
	return name, nil
}

// Replace the backup itself by rename so an existing .bak symlink is never followed.
func backup(root *os.Root, name string) (bool, error) {
	old, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	tmp, err := stageFile(root, old)
	if err != nil {
		return false, err
	}
	defer root.Remove(tmp)
	return true, root.Rename(tmp, name+".bak")
}

func composeCmd(ctx context.Context, p ComposeProject, args ...string) *exec.Cmd {
	flags := []string{"compose", "-p", p.Name}
	for _, file := range p.ConfigFiles {
		flags = append(flags, "-f", file)
	}
	cmd := exec.CommandContext(ctx, "docker", append(flags, args...)...)
	cmd.Dir = p.WorkDir
	// Cancel both the Docker CLI and its Compose plugin.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return cmd
}

func saveFiles(ctx context.Context, root *os.Root, p ComposeProject, yaml, env string) error {
	if strings.TrimSpace(yaml) == "" {
		return invalid("Compose 配置不能为空")
	}
	config := filepath.Base(p.ConfigFiles[0])
	tmp, err := stageFile(root, []byte(yaml))
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	tmpEnv, err := stageFile(root, []byte(env))
	if err != nil {
		return err
	}
	defer root.Remove(tmpEnv)
	p.ConfigFiles = append([]string{filepath.Join(p.WorkDir, tmp)}, p.ConfigFiles[1:]...)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := composeCmd(ctx, p, "--env-file", tmpEnv, "config", "--quiet").Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return invalid("Compose 校验失败，请检查 YAML、环境变量和引用文件")
	}
	if _, err = backup(root, config); err != nil {
		return err
	}
	hadEnv, err := backup(root, ".env")
	if err != nil {
		return err
	}
	if err = root.Rename(tmpEnv, ".env"); err != nil {
		return err
	}
	if err = root.Rename(tmp, config); err != nil {
		if hadEnv {
			_ = root.Rename(".env.bak", ".env")
		} else {
			_ = root.Remove(".env")
		}
		return err
	}
	return nil
}

var sensitiveOutput = regexp.MustCompile(`(?i)password|passwd|secret|token|authorization|api[_-]?key|://[^/\s]+:[^/\s]*@`)

func runCompose(ctx context.Context, p ComposeProject, rec *jobs.Recorder, args ...string) error {
	if rec != nil {
		rec.SetStage(strings.Join(args, " "))
	}
	cmd := composeCmd(ctx, p, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		return errors.New("无法启动 Docker Compose")
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		if rec != nil {
			line := scanner.Text()
			if sensitiveOutput.MatchString(line) {
				line = "[已隐藏敏感输出]"
			}
			rec.Log(line)
		}
	}
	if scanner.Err() != nil {
		_ = cmd.Cancel()
	}
	if err = cmd.Wait(); err != nil || scanner.Err() != nil {
		return fmt.Errorf("Compose %s 执行失败", args[0])
	}
	return nil
}

func (m *Manager) RunComposeAction(ctx context.Context, name, action string, rec *jobs.Recorder) error {
	if err := ValidateComposeAction(action); err != nil {
		return err
	}
	unlock, err := m.lockProject(name)
	if err != nil {
		return err
	}
	defer unlock()
	p, err := m.findProject(ctx, name)
	if err != nil {
		return err
	}
	root, err := openProject(p)
	if err != nil {
		return err
	}
	defer root.Close()
	if action == "pull_up" {
		if err = runCompose(ctx, p, rec, "pull"); err != nil {
			return err
		}
		action = "up"
	}
	if action == "up" {
		return runCompose(ctx, p, rec, "up", "-d")
	}
	return runCompose(ctx, p, rec, action)
}

func (m *Manager) DeleteManagedCompose(ctx context.Context, name string) error {
	unlock, err := m.lockProject(name)
	if err != nil {
		return err
	}
	defer unlock()
	p, err := m.findProject(ctx, name)
	if err != nil {
		return err
	}
	if !p.Managed || p.WorkDir != filepath.Join(AppsDir, name) {
		return ErrComposeAccess
	}
	root, err := openProject(p)
	if err != nil {
		return err
	}
	defer root.Close()
	apps, err := os.OpenRoot(AppsDir)
	if err != nil {
		return err
	}
	defer apps.Close()
	if err = runCompose(ctx, p, nil, "down"); err != nil {
		return err
	}
	orig, err := root.Stat(".")
	if err != nil {
		return err
	}
	now, err := apps.Lstat(name)
	if err != nil || !os.SameFile(orig, now) {
		return ErrComposeAccess
	}
	return apps.RemoveAll(name)
}
