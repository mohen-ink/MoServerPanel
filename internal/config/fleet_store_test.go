package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFleetLegacyConfigAndRollback(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "store"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := WritePrivate(filepath.Join(dir, "store", "config.json"), []byte(`{"port":9123,"auth":{"jwtSecret":"preserve-me"}}`)); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.GetConfig()
	if cfg.Fleet.Mode != "standalone" || cfg.Fleet.InstanceID == "" || cfg.Port != 9123 || cfg.Auth.JWTSecret != "preserve-me" {
		t.Fatal("legacy migration changed local settings")
	}
	if err := store.UpdateFleet(func(d *FleetRecords) error {
		d.Nodes = append(d.Nodes, FleetNode{ID: "original"})
		d.Enrollments = append(d.Enrollments, FleetEnrollment{ID: "unused"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	abort := errors.New("abort")
	if err := store.UpdateFleet(func(d *FleetRecords) error {
		d.Nodes[0].ID = "changed"
		d.Enrollments[0].Used = true
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	reloaded, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.GetConfig().Fleet.InstanceID != cfg.Fleet.InstanceID {
		t.Fatal("unstable instance ID")
	}
	for _, s := range []*Store{store, reloaded} {
		if s.FleetNodes()[0].ID != "original" || s.fleet.Enrollments[0].Used {
			t.Fatal("aborted transaction leaked")
		}
	}
}
