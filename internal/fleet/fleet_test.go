package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func testHub(t *testing.T) *Hub {
	t.Helper()
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := NewHub(st)
	if err = h.Configure("hub", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.CloseAll)
	return h
}

func enrollNode(t *testing.T, h *Hub) Identity {
	t.Helper()
	inv, err := h.CreateEnrollment("node", false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := h.Redeem(EnrollmentRequest{Token: inv.Token})
	if err != nil {
		t.Fatal(err)
	}
	return result.Identity
}

func TestEnrollmentAtomicConsumptionAndExpiry(t *testing.T) {
	h := testHub(t)
	inv, err := h.CreateEnrollment("edge", true)
	if err != nil || len(inv.Token) != 64 || time.Until(inv.ExpiresAt) < 9*time.Minute {
		t.Fatal("invalid invitation", err)
	}
	req := EnrollmentRequest{Token: inv.Token}
	results := make(chan EnrollmentResult, 8)
	for range cap(results) {
		go func() {
			r, err := h.Redeem(req)
			if err != nil && !errors.Is(err, ErrInvalidToken) {
				t.Error(err)
			}
			results <- r
		}()
	}
	var accepted int
	var result EnrollmentResult
	for range cap(results) {
		if r := <-results; r.NodeSecret != "" {
			accepted++
			result = r
		}
	}
	if accepted != 1 || result.NodeID != inv.NodeID || !result.ManagedOnly || result.Name != "edge" || len(result.NodeSecret) != 64 {
		t.Fatalf("successful redemptions = %d, invalid identity", accepted)
	}
	data, err := os.ReadFile(filepath.Join(h.store.StoreDir(), "fleet_nodes.json"))
	if err != nil || strings.Contains(string(data), inv.Token) || strings.Contains(string(data), result.NodeSecret) || !strings.Contains(string(data), digest(result.NodeSecret)) {
		t.Fatal("unexpected credential storage", err)
	}
	store, err := config.NewStore(h.store.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	restored := NewHub(store)
	defer restored.CloseAll()
	if _, err = restored.Redeem(req); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("token reused after restart", err)
	}
	if restored.Nodes()[0].Status != "pending" {
		t.Fatal("expected pending")
	}
	expired, err := restored.CreateEnrollment("expired", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateFleet(func(data *config.FleetRecords) error {
		data.Enrollments[len(data.Enrollments)-1].ExpiresAt = time.Now().Add(-time.Second)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = restored.Redeem(EnrollmentRequest{Token: expired.Token}); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("expired token accepted", err)
	}
}

func eventually(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for Fleet state")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func openAgent(t *testing.T, ts *httptest.Server, id Identity, instance string) *yamux.Session {
	t.Helper()
	ws, _, err := dial(t.Context(), ts.Client(), ts.URL, id)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session(t.Context(), ws, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	control, err := s.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(control).Encode(hello{Type: "hello", ProtocolVersion: ProtocolVersion, InstanceID: instance, NodeID: id.NodeID, HubID: id.HubID}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStaleSessionCannotRemoveNew(t *testing.T) {
	h := testHub(t)
	id := enrollNode(t, h)
	ts := httptest.NewTLSServer(http.HandlerFunc(h.Connect))
	defer ts.Close()
	s1 := openAgent(t, ts, id, "agent")
	eventually(t, func() bool { _, ok := h.GetPeer(id.NodeID); return ok })
	first, _ := h.GetPeer(id.NodeID)
	s2 := openAgent(t, ts, id, "agent")
	eventually(t, s1.IsClosed)
	second, ok := h.GetPeer(id.NodeID)
	if !ok || second.Generation <= first.Generation || second.Transport == first.Transport {
		t.Fatal("peer not replaced")
	}
	h.unregister(first)
	if p, ok := h.GetPeer(id.NodeID); !ok || p != second || s2.IsClosed() {
		t.Fatal("stale cleanup removed new session")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := second.OpenStream(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := h.DeleteNode(id.NodeID); err != nil {
		t.Fatal(err)
	}
	eventually(t, s2.IsClosed)
	if len(h.Nodes()) != 0 {
		t.Fatal("node still listed")
	}
}

func TestConnectAuthAndImmediateRevocation(t *testing.T) {
	h := testHub(t)
	id := enrollNode(t, h)
	ts := httptest.NewServer(http.HandlerFunc(h.Connect))
	defer ts.Close()
	reject := func(secret string, want int) {
		t.Helper()
		ws, resp, err := dial(t.Context(), ts.Client(), ts.URL, Identity{NodeSecret: secret})
		if ws != nil {
			ws.CloseNow()
		}
		if err == nil || resp == nil || resp.StatusCode != want {
			t.Fatalf("expected %d, got %v, %v", want, resp, err)
		}
	}
	reject("wrong", 401)
	self := openAgent(t, ts, id, id.HubID)
	eventually(t, self.IsClosed)
	if h.Nodes()[0].Status != "pending" {
		t.Fatal("accepted self connection")
	}
	s := openAgent(t, ts, id, "agent")
	eventually(t, func() bool { return h.Nodes()[0].Status == "stale" })
	p, _ := h.GetPeer(id.NodeID)
	if err := h.RevokeNode(id.NodeID); err != nil {
		t.Fatal(err)
	}
	if !p.Session.IsClosed() || h.Nodes()[0].Status != "revoked" {
		t.Fatal("revocation did not close session")
	}
	eventually(t, s.IsClosed)
	reject(id.NodeSecret, 403)
}

func TestAgentReconnectAfterHubRestart(t *testing.T) {
	t.Parallel()
	h := testHub(t)
	id := enrollNode(t, h)
	ts := httptest.NewServer(http.HandlerFunc(h.Connect))
	defer ts.Close()
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveFleetIdentity(id); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Fleet.Mode, c.Fleet.HubURL = "agent", ts.URL
		c.Proxy.Mode = "direct"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sys := sysinfo.NewCollector()
	agent, err := StartAgent(t.Context(), store, "agent-test", sys, func(Identity) http.Handler {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/dashboard", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(sys.Collect()) })
		return mux
	})
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Stop()
	eventually(t, func() bool { return h.Nodes()[0].Status == "online" })
	addr := ts.Listener.Addr().String()
	h.CloseAll()
	ts.Close()
	reloaded, err := config.NewStore(h.store.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	next := NewHub(reloaded)
	defer next.CloseAll()
	if next.Nodes()[0].Status != "offline" {
		t.Fatal("expected offline after restart")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(next.Connect)}
	go server.Serve(listener)
	defer server.Close()
	eventually(t, func() bool { return next.Nodes()[0].Status == "online" })
	p, _ := next.GetPeer(id.NodeID)
	resp, err := (&http.Client{Transport: p.Transport, Timeout: 3 * time.Second}).Get("http://agent/api/dashboard")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var overview sysinfo.Overview
	if err = json.NewDecoder(resp.Body).Decode(&overview); err != nil || overview.CollectedAt.IsZero() {
		t.Fatal("no live overview after restart", err)
	}
	if err = next.RevokeNode(id.NodeID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-agent.done:
	case <-time.After(5 * time.Second):
		t.Fatal("agent did not stop on 403")
	}
}

func TestCredentialsNeverFollowRedirect(t *testing.T) {
	var calls atomic.Int32
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer dst.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dst.URL, 307) }))
	defer src.Close()
	direct := func() config.ProxyConfig { return config.ProxyConfig{Mode: "direct"} }
	if _, err := Enroll(t.Context(), src.URL, "token", "", false, direct); err == nil {
		t.Fatal("accepted redirect")
	}
	client := newClient(direct)
	defer client.CloseIdleConnections()
	_, resp, err := dial(t.Context(), client, src.URL, Identity{NodeSecret: "secret"})
	if err == nil || resp == nil || resp.StatusCode != 307 || calls.Load() != 0 {
		t.Fatal("followed redirect", err)
	}
	resp.Body.Close()
}

func TestRevocationDuringHello(t *testing.T) {
	h := testHub(t)
	id := enrollNode(t, h)
	ts := httptest.NewServer(http.HandlerFunc(h.Connect))
	defer ts.Close()
	ws, _, err := dial(t.Context(), ts.Client(), ts.URL, id)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	s, err := session(t.Context(), ws, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	control, err := s.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	if err = h.RevokeNode(id.NodeID); err != nil {
		t.Fatal(err)
	}
	_ = json.NewEncoder(control).Encode(hello{Type: "hello", ProtocolVersion: ProtocolVersion, InstanceID: "agent", NodeID: id.NodeID, HubID: id.HubID})
	eventually(t, s.IsClosed)
	if _, ok := h.GetPeer(id.NodeID); ok || h.Nodes()[0].Status != "revoked" {
		t.Fatal("late hello undid revocation")
	}
}

func TestWSSHeartbeatAndShutdown(t *testing.T) {
	t.Parallel()
	h := testHub(t)
	id := enrollNode(t, h)
	ts := httptest.NewTLSServer(http.HandlerFunc(h.Connect))
	defer ts.Close()
	// Exercise a hijacked connection inside the WSS/yamux tunnel without starting a shell.
	exited := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(exited)
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		_, _, _ = ws.Read(r.Context())
	})
	a := Agent{
		cfg: config.FleetConfig{InstanceID: "agent", HubURL: ts.URL},
		id:  id, sys: sysinfo.NewCollector(), handler: handler, client: ts.Client(), version: "test",
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.connect(ctx) }()
	eventually(t, func() bool { return h.Nodes()[0].Status == "online" })
	first := h.Nodes()[0].SnapshotAt
	p, ok := h.GetPeer(id.NodeID)
	if !ok {
		t.Fatal("no peer")
	}
	ws, _, err := websocket.Dial(ctx, "ws://agent/api/terminal/ws", &websocket.DialOptions{HTTPClient: &http.Client{Transport: p.Transport, Timeout: 3 * time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	eventually(t, func() bool { return h.Nodes()[0].SnapshotAt.After(first) })
	h.mu.Lock()
	p.SnapshotAt = time.Now().Add(-staleAfter - time.Second)
	h.mu.Unlock()
	if h.Nodes()[0].Status != "stale" {
		t.Fatal("missing stale state")
	}
	h.mu.Lock()
	p.LastSeen = time.Now().Add(-offlineAfter - time.Second)
	h.mu.Unlock()
	if h.Nodes()[0].Status != "offline" {
		t.Fatal("missing offline state")
	}
	h.CloseAll()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("agent listener remained open")
	}
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("hijacked handler remained open")
	}
}
