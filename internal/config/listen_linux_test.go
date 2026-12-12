//go:build linux

package config

import "testing"

func TestLinuxDefaultListenerIsLoopback(t *testing.T) {
	if got := DefaultPanelConfig("secret").ListenAddr; got != "127.0.0.1" {
		t.Fatalf("Linux default listener = %q, want 127.0.0.1", got)
	}
}
