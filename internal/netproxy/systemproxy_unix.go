//go:build !windows

package netproxy

import (
	"net/http"
	"net/url"
)

func resolveSystemProxy(req *http.Request) (*url.URL, error) { return nil, nil }
func detectSystemProxy() (string, string)                    { return "", "" }
