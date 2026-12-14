//go:build windows

package nginx

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func hasEmbeddedNginx() bool { return true }

func checkStaticRootReadable(string) error { return nil }

const tempPaths = ""

func managedProcess(pid int32, dir string) bool { return pid > 0 && dir != "" }
func resolveNginxDir(store *config.Store, customPath string) string {
	if strings.TrimSpace(customPath) != "" {
		return config.ExpandLongPath(strings.TrimSpace(customPath))
	}
	return store.NginxDir()
}
func validateNginxCustomPath(*string) error { return nil }
func mimeTypesPath() string                 { return "mime.types" }
func nginxExecutablePath(dir string) string { return filepath.Join(dir, "nginx.exe") }
func writeManagedConfig(path string, data []byte, mode os.FileMode) error {
	return os.WriteFile(path, data, mode)
}
