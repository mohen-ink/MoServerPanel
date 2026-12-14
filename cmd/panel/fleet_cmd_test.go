package main

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestFleetCLIJoinStatusLeave(t *testing.T) {
	hubStore, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer("test", hubStore, nil, nil, nil, nil, nil, api.PlatformServices{}, nil, nil)
	defer srv.Hub().CloseAll()
	if err = srv.Hub().Configure("hub", ""); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	t.Run("uninitialized local listener", func(t *testing.T) {
		dir := t.TempDir()
		inv, err := srv.Hub().CreateEnrollment("local", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := fleetCmd([]string{"join", "--hub", ts.URL, "--token", inv.Token, "--data-dir", dir}, nil, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		store, err := config.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg := store.GetConfig(); cfg.Fleet.ManagedOnly || cfg.ListenAddr != "127.0.0.1" {
			t.Fatal("uninitialized agent must listen on loopback only")
		}
	})
	for _, stdin := range []bool{true, false} {
		dir := t.TempDir()
		inv, err := srv.Hub().CreateEnrollment("hub-name", stdin)
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"join", "--hub", ts.URL + "/", "--data-dir", dir, "--name", "edge"}
		if stdin {
			args = append(args, "--token-stdin")
		} else {
			args = append(args, "--token", inv.Token, "--managed-only")
		}
		var out bytes.Buffer
		if err = fleetCmd(args, strings.NewReader(inv.Token+"\r\n"), &out); err != nil {
			t.Fatal(err)
		}
		store, err := config.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg := store.GetConfig()
		id, err := store.LoadFleetIdentity()
		if err != nil || id.NodeID != inv.NodeID || id.HubID != hubStore.GetConfig().Fleet.InstanceID || id.Name != "edge" || id.NodeSecret == "" || !cfg.Fleet.IsManagedOnly() || cfg.ListenAddr != "127.0.0.1" || cfg.Fleet.HubURL != ts.URL {
			t.Fatal("incomplete join", err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(store.StoreDir(), "fleet_identity.json"))
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("expected private identity file", err)
			}
		}
		if err = fleetCmd([]string{"status", "--data-dir", dir}, nil, &out); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{cfg.Fleet.InstanceID, inv.NodeID, ts.URL, "Mode: agent", "ManagedOnly: true"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("missing status field %s", want)
			}
		}
		if strings.Contains(out.String(), inv.Token) || strings.Contains(out.String(), id.NodeSecret) {
			t.Fatal("CLI leaked credentials")
		}
		if err = fleetCmd([]string{"leave", "--data-dir", dir}, nil, &out); err != nil {
			t.Fatal(err)
		}
		store, err = config.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg2 := store.GetConfig().Fleet; cfg2.Mode != "standalone" || cfg2.ManagedOnly || cfg2.HubURL != "" || cfg2.InstanceID != cfg.Fleet.InstanceID {
			t.Fatal("leave did not restore standalone")
		}
		if _, err := store.LoadFleetIdentity(); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("identity remained", err)
		}
	}
}
