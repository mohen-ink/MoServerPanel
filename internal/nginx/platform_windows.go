//go:build windows

package nginx

import (
	"os"
	"path/filepath"
	"strings"

	"win-server-panel/internal/config"
)

func hasEmbeddedNginx() bool { return true }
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
