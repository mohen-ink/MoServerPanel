package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
)

func (s *Store) FleetNodes() []FleetNode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.fleet.Nodes)
}

// UpdateFleet commits enrollment consumption and node creation in one rename.
func (s *Store) UpdateFleet(fn func(*FleetRecords) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := FleetRecords{slices.Clone(s.fleet.Nodes), slices.Clone(s.fleet.Enrollments)}
	if err := fn(&next); err != nil {
		return err
	}
	if err := atomicWriteJSON(filepath.Join(s.StoreDir(), "fleet_nodes.json"), next); err != nil {
		return err
	}
	s.fleet = next
	return nil
}

func (s *Store) LoadFleetIdentity() (FleetIdentity, error) {
	var id FleetIdentity
	err := readJSON(filepath.Join(s.StoreDir(), "fleet_identity.json"), &id)
	return id, err
}

func (s *Store) SaveFleetIdentity(id FleetIdentity) error {
	return atomicWriteJSON(filepath.Join(s.StoreDir(), "fleet_identity.json"), id)
}

func (s *Store) ClearFleetIdentity() error {
	err := os.Remove(filepath.Join(s.StoreDir(), "fleet_identity.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
