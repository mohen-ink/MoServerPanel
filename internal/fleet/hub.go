package fleet

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

var (
	ErrNotFound     = errors.New("节点不存在")
	ErrInvalidToken = errors.New("接入码无效、已使用或已过期")
	ErrDisabled     = errors.New("未启用主控模式")
)

type Hub struct {
	store      *config.Store
	mu         sync.Mutex
	peers      map[string]*Peer
	generation uint64
	// The lifetime also covers upgraded sockets still waiting for hello.
	lifetime context.Context
	cancel   context.CancelFunc
}

func NewHub(store *config.Store) *Hub {
	ctx, cancel := context.WithCancel(context.Background())
	return &Hub{store: store, peers: make(map[string]*Peer), lifetime: ctx, cancel: cancel}
}

func (h *Hub) Configure(mode, publicURL string) error {
	if mode != "standalone" && mode != "hub" {
		return errors.New("仅支持 standalone 或 hub 模式")
	}
	if publicURL != "" {
		if err := ValidateURL(publicURL); err != nil {
			return err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.store.UpdateConfig(func(c *config.PanelConfig) error {
		if c.Fleet.Mode == "agent" {
			return errors.New("受管节点请先执行 fleet leave")
		}
		c.Fleet.Mode = mode
		c.Fleet.PublicURL = publicURL
		return nil
	}); err != nil {
		return err
	}
	if mode != "hub" {
		h.closeLocked()
	} else if h.lifetime.Err() != nil {
		h.lifetime, h.cancel = context.WithCancel(context.Background())
	}
	return nil
}

func randomSecret() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type Invitation struct {
	NodeID    string    `json:"nodeId"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (h *Hub) CreateEnrollment(name string, managedOnly bool) (Invitation, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store.GetConfig().Fleet.Mode != "hub" {
		return Invitation{}, ErrDisabled
	}
	now := time.Now()
	inv := Invitation{rand.Text(), randomSecret(), now.Add(10 * time.Minute)}
	err := h.store.UpdateFleet(func(data *config.FleetRecords) error {
		data.Enrollments = slices.DeleteFunc(data.Enrollments, func(e config.FleetEnrollment) bool { return !now.Before(e.ExpiresAt) })
		data.Enrollments = append(data.Enrollments, config.FleetEnrollment{
			ID: inv.NodeID, Name: strings.TrimSpace(name), TokenHash: digest(inv.Token), ManagedOnly: managedOnly, CreatedAt: now, ExpiresAt: inv.ExpiresAt,
		})
		return nil
	})
	if err != nil {
		return Invitation{}, err
	}
	return inv, nil
}

func (h *Hub) Redeem(req EnrollmentRequest) (EnrollmentResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cfg := h.store.GetConfig().Fleet
	if cfg.Mode != "hub" {
		return EnrollmentResult{}, ErrDisabled
	}
	var result EnrollmentResult
	hash := digest(req.Token)
	err := h.store.UpdateFleet(func(data *config.FleetRecords) error {
		for i := range data.Enrollments {
			e := &data.Enrollments[i]
			if e.Used || !time.Now().Before(e.ExpiresAt) || subtle.ConstantTimeCompare([]byte(hash), []byte(e.TokenHash)) != 1 {
				continue
			}
			e.Used = true
			name := strings.TrimSpace(req.Name)
			if name == "" {
				name = e.Name
			}
			if name == "" {
				name = e.ID
			}
			result = EnrollmentResult{
				Identity:    Identity{NodeID: e.ID, HubID: cfg.InstanceID, NodeSecret: randomSecret(), Name: name},
				ManagedOnly: req.ManagedOnly || e.ManagedOnly,
			}
			data.Nodes = append(data.Nodes, config.FleetNode{
				ID: e.ID, Name: name, SecretHash: digest(result.NodeSecret), ManagedOnly: result.ManagedOnly, CreatedAt: time.Now(),
			})
			return nil
		}
		return ErrInvalidToken
	})
	if err != nil {
		return EnrollmentResult{}, err
	}
	return result, nil
}

func (h *Hub) updateNode(id string, fn func(*config.FleetNode)) error {
	return h.store.UpdateFleet(func(data *config.FleetRecords) error {
		for i := range data.Nodes {
			if data.Nodes[i].ID == id {
				if fn == nil {
					data.Nodes = slices.Delete(data.Nodes, i, i+1)
				} else {
					fn(&data.Nodes[i])
				}
				return nil
			}
		}
		return ErrNotFound
	})
}

func (h *Hub) PatchNode(id string, name, remark *string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.updateNode(id, func(n *config.FleetNode) {
		if name != nil {
			n.Name = strings.TrimSpace(*name)
		}
		if remark != nil {
			n.Remark = strings.TrimSpace(*remark)
		}
	})
}

func (h *Hub) RevokeNode(id string) error { return h.disconnect(id, false) }
func (h *Hub) DeleteNode(id string) error { return h.disconnect(id, true) }

func (h *Hub) disconnect(id string, remove bool) error {
	h.mu.Lock()
	p := h.peers[id]
	var change func(*config.FleetNode)
	if !remove {
		change = func(n *config.FleetNode) {
			n.Revoked = true
			if p != nil {
				n.LastSeen = p.LastSeen
			}
		}
	}
	err := h.updateNode(id, change)
	if err == nil {
		delete(h.peers, id)
	}
	h.mu.Unlock()
	if err == nil && p != nil {
		p.close()
	}
	return err
}
