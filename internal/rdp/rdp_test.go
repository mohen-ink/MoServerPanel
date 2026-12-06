package rdp

import (
	"testing"

	"win-server-panel/internal/config"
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
