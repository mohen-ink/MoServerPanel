package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func Enroll(ctx context.Context, hubURL, token, name string, managedOnly bool, proxyProvider func() config.ProxyConfig) (EnrollmentResult, error) {
	var result EnrollmentResult
	if err := ValidateURL(hubURL); err != nil {
		return result, err
	}
	client := newClient(proxyProvider)
	defer client.CloseIdleConnections()
	body, err := json.Marshal(EnrollmentRequest{token, name, managedOnly})
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(hubURL, "/")+"/api/fleet/enroll", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("兑换接入码失败 (HTTP %d)", resp.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return EnrollmentResult{}, err
	}
	if result.NodeID == "" || result.HubID == "" || result.NodeSecret == "" {
		return EnrollmentResult{}, errors.New("主控返回的凭证不完整")
	}
	result.ManagedOnly = result.ManagedOnly || managedOnly
	return result, nil
}

type HandlerFactory func(Identity) http.Handler

type Agent struct {
	cfg     config.FleetConfig
	id      Identity
	version string
	sys     *sysinfo.Collector
	handler http.Handler
	client  *http.Client
	cancel  context.CancelFunc
	done    chan struct{}
}

func StartAgent(parent context.Context, store *config.Store, version string, sys *sysinfo.Collector, factory HandlerFactory) (*Agent, error) {
	cfg := store.GetConfig().Fleet
	if err := ValidateURL(cfg.HubURL); err != nil {
		return nil, err
	}
	id, err := store.LoadFleetIdentity()
	if err != nil {
		return nil, err
	}
	if cfg.Mode != "agent" || id.NodeID == "" || id.NodeSecret == "" || id.HubID == "" || id.HubID == cfg.InstanceID {
		return nil, errors.New("无效的 Fleet 节点身份或主控指向自身")
	}
	ctx, cancel := context.WithCancel(parent)
	a := &Agent{
		cfg: cfg, id: id, version: version, sys: sys, handler: factory(id),
		client: newClient(func() config.ProxyConfig { return store.GetConfig().Proxy }),
		cancel: cancel, done: make(chan struct{}),
	}
	go a.run(ctx)
	return a, nil
}

func (a *Agent) Stop() {
	a.cancel()
	<-a.done
}

var errDenied = errors.New("主控拒绝了节点凭证，节点可能已吊销，请重新接入")

func (a *Agent) run(ctx context.Context) {
	defer close(a.done)
	defer a.client.CloseIdleConnections()
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := a.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errDenied) {
			log.Printf("[fleet] %v，停止重试", err)
			return
		}
		if time.Since(started) > offlineAfter {
			delay = time.Second
		}
		wait := delay - delay/10 + rand.N(delay/5)
		wait = min(30*time.Second, max(time.Second, wait))
		log.Printf("[fleet] 连接中断 (%v)，%s 后重试", err, wait.Round(time.Millisecond))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		delay = min(30*time.Second, delay*2)
	}
}

func (a *Agent) connect(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ws, resp, err := dial(ctx, a.client, a.cfg.HubURL, a.id)
	if err != nil {
		if resp != nil && (resp.StatusCode == 401 || resp.StatusCode == 403) {
			return errDenied
		}
		return err
	}
	defer ws.CloseNow()
	s, err := session(ctx, ws, true)
	if err != nil {
		return err
	}
	defer s.Close()
	handshake, stop := context.WithTimeout(ctx, handshakeTimeout)
	control, err := openStream(handshake, s)
	stop()
	if err != nil {
		return err
	}
	first := a.sys.Collect()
	enc := json.NewEncoder(control)
	_ = control.SetWriteDeadline(time.Now().Add(handshakeTimeout))
	err = enc.Encode(hello{
		Type: "hello", ProtocolVersion: ProtocolVersion,
		NodeID: a.id.NodeID, HubID: a.id.HubID, InstanceID: a.cfg.InstanceID,
		OS: first.OS, Platform: first.Platform, Arch: first.Arch,
		PanelVersion: a.version, ManagedOnly: a.cfg.ManagedOnly,
	})
	if err != nil {
		return err
	}
	samples := make(chan sysinfo.Overview, 1)
	samples <- first
	go a.sample(ctx, samples)
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case ov := <-samples:
				_ = control.SetWriteDeadline(time.Now().Add(staleAfter))
				if err := enc.Encode(snapshotMessage{"snapshot", &NodeSnapshot{ov, a.version, a.cfg.ManagedOnly}}); err != nil {
					return
				}
			}
		}
	}()
	// Session is a net.Listener and tracks every stream, including hijacked WebSockets.
	// Closing the session also wakes Serve and all active stream reads.
	srv := &http.Server{Handler: a.handler, ReadHeaderTimeout: handshakeTimeout, BaseContext: func(net.Listener) context.Context { return ctx }}
	defer srv.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = ws.CloseNow() })
	defer stopClose()
	return srv.Serve(s)
}

func (a *Agent) sample(ctx context.Context, out chan sysinfo.Overview) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ov := a.sys.Collect()
			// A blocked control stream only retains the newest sample.
			select {
			case <-out:
			default:
			}
			out <- ov
		}
	}
}
