//go:build !windows

package config

func ExpandLongPath(path string) string { return path }
