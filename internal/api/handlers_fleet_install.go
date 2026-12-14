package api

import (
	_ "embed"
	"io"
	"net/http"
	"strings"
)

//go:embed install.sh
var installLinux string

//go:embed install.ps1
var installWindows string

func installScript(script string) http.HandlerFunc {
	clean := strings.TrimPrefix(script, "\ufeff")
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, clean)
	}
}
