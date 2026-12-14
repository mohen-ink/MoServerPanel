package fleet

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/hashicorp/yamux"
)

type Peer struct {
	NodeID      string
	Generation  uint64
	Session     *yamux.Session
	Transport   *http.Transport
	ConnectedAt time.Time
	Cancel      context.CancelFunc
	// Heartbeat fields are read and written under Hub.mu.
	LastSeen   time.Time
	Snapshot   *NodeSnapshot
	SnapshotAt time.Time
}

func newPeer(id string, s *yamux.Session, cancel context.CancelFunc) *Peer {
	now := time.Now()
	p := &Peer{NodeID: id, Session: s, Cancel: cancel, ConnectedAt: now, LastSeen: now}
	p.Transport = &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return p.OpenStream(ctx)
	}, IdleConnTimeout: 90 * time.Second}
	return p
}

func (p *Peer) OpenStream(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	return openStream(ctx, p.Session)
}

func (p *Peer) close() {
	p.Cancel()
	_ = p.Session.Close()
	p.Transport.CloseIdleConnections()
}
