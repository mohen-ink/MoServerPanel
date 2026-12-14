package fleet

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/netproxy"
)

func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("请提供不含凭证、查询参数或片段的 HTTP(S) 地址")
	}
	return nil
}

func newClient(proxyProvider func() config.ProxyConfig) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = netproxy.ProxyFunc(proxyProvider)
	return &http.Client{Transport: tr, Timeout: handshakeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func dial(ctx context.Context, client *http.Client, hubURL string, id Identity) (*websocket.Conn, *http.Response, error) {
	// coder/websocket converts http(s) to ws(s) and keeps HTTP proxy routing.
	endpoint := strings.TrimRight(hubURL, "/") + "/api/fleet/connect"
	return websocket.Dial(ctx, endpoint, &websocket.DialOptions{
		HTTPClient: client,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + id.NodeSecret}},
	})
}

func session(ctx context.Context, ws *websocket.Conn, client bool) (*yamux.Session, error) {
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	// NetConn disables the default limit. Restore a bound above yamux's 256 KiB window.
	ws.SetReadLimit(1 << 20)
	cfg := yamux.DefaultConfig()
	cfg.KeepAliveInterval = 15 * time.Second
	cfg.StreamOpenTimeout = handshakeTimeout
	cfg.LogOutput = io.Discard
	if client {
		return yamux.Client(conn, cfg)
	}
	return yamux.Server(conn, cfg)
}

// yamux.Open has no context. If cancellation wins, discard any late stream.
func openStream(ctx context.Context, s *yamux.Session) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result)
	go func() {
		c, err := s.Open()
		select {
		case ch <- result{c, err}:
		case <-ctx.Done():
			if c != nil {
				_ = c.Close()
			}
		}
	}()
	select {
	case r := <-ch:
		return r.conn, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
