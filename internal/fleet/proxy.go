package fleet

import (
	"net/http"
	"net/http/httputil"
)

// Proxy forwards a validated API path over the peer's yamux transport.
func (peer *Peer) Proxy(w http.ResponseWriter, r *http.Request, targetPath string) {
	proxy := httputil.ReverseProxy{
		Transport: peer.Transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = "fleet.internal"
			p.Out.URL.Path, p.Out.URL.RawPath = targetPath, ""
			p.Out.URL.RawQuery = p.In.URL.RawQuery
			// The terminal checks the browser's Origin against the original Host.
			p.Out.Host = p.In.Host
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del("Authorization")
			p.Out.Header.Del("Proxy-Authorization")
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			if r.Context().Err() != nil {
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"节点连接异常，请稍后重试"}`))
		},
	}
	proxy.ServeHTTP(w, r)
}
