//go:build windows

package rdp

import (
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestRDPReadAndStatusReadOnly(t *testing.T) {
	port := ReadPort()
	if port < 1 || port > 65535 {
		t.Fatalf("ReadPort() returned invalid port: %d", port)
	}

	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store, nil)
	st := mgr.Status()
	if st.Port != port {
		t.Fatalf("Status().Port = %d, want %d", st.Port, port)
	}
	if !st.Fail2BanEnabled {
		t.Fatal("expected default Fail2BanEnabled=true")
	}

	// Ensure WTS session enumeration does not crash on the local Windows host
	sessions, err := ListSessions()
	if err != nil {
		t.Fatalf("ListSessions() error: %v", err)
	}
	t.Logf("RDP port=%d enabled=%v svc=%s listening=%v sessions=%d",
		st.Port, st.Enabled, st.ServiceStatus, st.ListeningPorts, len(sessions))
}

func TestLocalAccountsAndLockoutPolicyReadOnly(t *testing.T) {
	pol, err := GetLockoutPolicy()
	if err != nil {
		t.Fatalf("GetLockoutPolicy failed: %v", err)
	}
	users, err := ListLocalUsers()
	if err != nil {
		t.Fatalf("ListLocalUsers failed: %v", err)
	}
	if len(users) == 0 {
		t.Fatal("expected at least 1 local Windows user")
	}
	t.Logf("LockoutPolicy: enabled=%v threshold=%d durMin=%d obsMin=%d",
		pol.Enabled, pol.Threshold, pol.DurationMinutes, pol.ObservationWindowMinutes)
	for _, u := range users {
		t.Logf("User: name=%q admin=%v enabled=%v locked=%v badPw=%d",
			u.Username, u.IsAdmin, u.Enabled, u.Locked, u.BadPwCount)
	}
}
