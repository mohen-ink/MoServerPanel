package fleet

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func (h *Hub) GetPeer(id string) (*Peer, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.peers[id]
	if p == nil || p.Session.IsClosed() || time.Since(p.LastSeen) > offlineAfter {
		return nil, false
	}
	return p, true
}

func (h *Hub) Connect(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	lifetime := h.lifetime
	cfg := h.store.GetConfig().Fleet
	h.mu.Unlock()
	if cfg.Mode != "hub" || lifetime.Err() != nil {
		http.NotFound(w, r)
		return
	}
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || secret == "" {
		http.Error(w, "unauthorized", 401)
		return
	}
	hash := digest(secret)
	var id string
	for _, node := range h.store.FleetNodes() {
		if subtle.ConstantTimeCompare([]byte(hash), []byte(node.SecretHash)) == 1 {
			if node.Revoked {
				http.Error(w, "revoked", 403)
				return
			}
			id = node.ID
			break
		}
	}
	if id == "" {
		http.Error(w, "unauthorized", 401)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(lifetime)
	defer cancel()
	s, err := session(ctx, ws, false)
	if err != nil {
		return
	}
	defer s.Close()
	handshake, stop := context.WithTimeout(ctx, handshakeTimeout)
	defer stop()
	control, err := s.AcceptStreamWithContext(handshake)
	if err != nil {
		return
	}
	deadline, _ := handshake.Deadline()
	_ = control.SetReadDeadline(deadline)
	scanner := bufio.NewScanner(control)
	scanner.Buffer(nil, 1<<20)
	var msg hello
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &msg) != nil || msg.Type != "hello" ||
		msg.ProtocolVersion != ProtocolVersion || msg.InstanceID == "" || msg.InstanceID == cfg.InstanceID ||
		msg.HubID != cfg.InstanceID || msg.NodeID != id {
		return
	}
	stop()
	p := newPeer(id, s, cancel)
	if !h.register(ctx, p, msg, hash) {
		return
	}
	defer h.unregister(p)
	for {
		_ = control.SetReadDeadline(time.Now().Add(offlineAfter))
		var m snapshotMessage
		if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &m) != nil || m.Type != "snapshot" || m.Snapshot == nil {
			return
		}
		h.mu.Lock()
		if h.peers[id] != p {
			h.mu.Unlock()
			return
		}
		p.LastSeen = time.Now()
		p.SnapshotAt = p.LastSeen
		p.Snapshot = m.Snapshot
		h.mu.Unlock()
	}
}

func (h *Hub) register(ctx context.Context, p *Peer, msg hello, hash string) bool {
	h.mu.Lock()
	// Recheck under the same lock used by revocation: hello can arrive much later than the upgrade.
	if ctx.Err() != nil || p.Session.IsClosed() {
		h.mu.Unlock()
		return false
	}
	err := h.store.UpdateFleet(func(data *config.FleetRecords) error {
		for i := range data.Nodes {
			n := &data.Nodes[i]
			if n.ID != p.NodeID || n.Revoked || subtle.ConstantTimeCompare([]byte(n.SecretHash), []byte(hash)) != 1 {
				continue
			}
			if n.ManagedOnly && !msg.ManagedOnly {
				return ErrInvalidToken
			}
			n.OS, n.Platform, n.Arch = msg.OS, msg.Platform, msg.Arch
			n.PanelVersion, n.ManagedOnly, n.LastSeen = msg.PanelVersion, msg.ManagedOnly, p.LastSeen
			return nil
		}
		return ErrNotFound
	})
	if err != nil {
		h.mu.Unlock()
		log.Printf("[fleet] rejected hello for %s: %v", p.NodeID, err)
		return false
	}
	h.generation++
	p.Generation = h.generation
	old := h.peers[p.NodeID]
	h.peers[p.NodeID] = p
	h.mu.Unlock()
	if old != nil {
		old.close()
	}
	return true
}

func (h *Hub) unregister(p *Peer) {
	h.mu.Lock()
	if h.peers[p.NodeID] == p {
		delete(h.peers, p.NodeID)
		if err := h.updateNode(p.NodeID, func(n *config.FleetNode) { n.LastSeen = p.LastSeen }); err != nil {
			log.Printf("[fleet] save last seen: %v", err)
		}
	}
	h.mu.Unlock()
	p.close()
}

func (h *Hub) closeLocked() {
	h.cancel()
	if len(h.peers) > 0 {
		if err := h.store.UpdateFleet(func(data *config.FleetRecords) error {
			for i := range data.Nodes {
				n := &data.Nodes[i]
				if p := h.peers[n.ID]; p != nil {
					n.LastSeen = p.LastSeen
				}
			}
			return nil
		}); err != nil {
			log.Printf("[fleet] save last seen: %v", err)
		}
	}
	for id, p := range h.peers {
		delete(h.peers, id)
		p.close()
	}
}

func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeLocked()
}

type NodeView struct {
	config.FleetNode
	Status      string        `json:"status"`
	ConnectedAt time.Time     `json:"connectedAt,omitzero"`
	SnapshotAt  time.Time     `json:"snapshotAt,omitzero"`
	Snapshot    *NodeSnapshot `json:"snapshot,omitempty"`
}

func (h *Hub) Nodes() []NodeView {
	h.mu.Lock()
	defer h.mu.Unlock()
	nodes := h.store.FleetNodes()
	out := make([]NodeView, 0, len(nodes))
	for _, node := range nodes {
		node.SecretHash = ""
		v := NodeView{FleetNode: node, Status: "offline"}
		p := h.peers[node.ID]
		switch {
		case node.Revoked:
			v.Status = "revoked"
		case p == nil:
			if node.LastSeen.IsZero() {
				v.Status = "pending"
			}
		case !p.Session.IsClosed() && time.Since(p.LastSeen) <= offlineAfter:
			v.LastSeen, v.ConnectedAt, v.SnapshotAt, v.Snapshot = p.LastSeen, p.ConnectedAt, p.SnapshotAt, p.Snapshot
			v.Status = "stale"
			if time.Since(p.SnapshotAt) <= staleAfter {
				v.Status = "online"
			}
		}
		out = append(out, v)
	}
	return out
}

type Overview struct {
	HubID string       `json:"hubId"`
	Local NodeSnapshot `json:"local"`
	Nodes []NodeView   `json:"nodes"`
}

func (h *Hub) Overview(local sysinfo.Overview, version string) Overview {
	return Overview{h.store.GetConfig().Fleet.InstanceID, NodeSnapshot{Overview: local, PanelVersion: version}, h.Nodes()}
}
