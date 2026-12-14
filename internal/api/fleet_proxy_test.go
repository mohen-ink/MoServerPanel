package api

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/fleet"
)

func TestFleetProxy(t *testing.T) {
	hub := fleetServer(t, "hub-version")
	ts := httptest.NewServer(hub.Handler())
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 10 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var cookie *http.Cookie
	request := func(method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if cookie != nil {
			req.AddCookie(cookie)
			req.Header.Set("Authorization", "Bearer browser")
			req.Header.Set("Proxy-Authorization", "Basic browser")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d (%v): %s", method, path, resp.StatusCode, want, err, data)
		}
		if path == "/api/auth/setup" || path == "/api/auth/login" {
			cookie = resp.Cookies()[0]
		} else if strings.HasPrefix(path, "/api/nodes/") && resp.Header.Get("Set-Cookie") != "" {
			t.Fatal("agent cookie reached browser")
		}
		return string(data)
	}
	request("GET", "/api/nodes/test/proxy/dashboard", "", 404)
	if err := hub.Hub().Configure("hub", ""); err != nil {
		t.Fatal(err)
	}
	const login = `{"username":"admin","password":"local-test-only"}`
	request("POST", "/api/auth/setup", login, 200)
	inv, err := hub.Hub().CreateEnrollment("edge", true)
	if err != nil {
		t.Fatal(err)
	}
	node, err := hub.Hub().Redeem(fleet.EnrollmentRequest{Token: inv.Token})
	if err != nil {
		t.Fatal(err)
	}
	prefix := "/api/nodes/" + node.NodeID + "/proxy/"
	if body := request("GET", prefix+"dashboard", "", 503); !strings.Contains(body, `"code":"NODE_OFFLINE"`) || !strings.Contains(body, "节点当前离线，请稍后重试") {
		t.Fatal(body)
	}

	agent := fleetServer(t, "edge-version")
	if err := agent.store.SaveFleetIdentity(node.Identity); err != nil {
		t.Fatal(err)
	}
	if err := agent.store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Fleet.Mode, c.Fleet.ManagedOnly, c.Fleet.HubURL = "agent", true, ts.URL
		c.Proxy.Mode = "direct"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a, err := fleet.StartAgent(t.Context(), agent.store, agent.version, agent.sys, func(id fleet.Identity) http.Handler {
		next := agent.FleetHandler(id)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, key := range []string{"Cookie", "Authorization", "Proxy-Authorization"} {
				if r.Header.Get(key) != "" {
					t.Errorf("agent received %s", key)
				}
			}
			switch r.URL.Path {
			case "/api/terminal/ws", "/api/docker/containers/web/exec/ws":
				shell := "bash"
				if strings.HasPrefix(r.URL.Path, "/api/docker/") {
					shell = "/bin/sh"
				}
				if r.Header.Get("Origin") != ts.URL || r.URL.Query().Get("shell") != shell {
					t.Error("lost origin or terminal query")
				}
				ws, err := termUpgrader.Upgrade(w, r, http.Header{"Set-Cookie": {"agent=ws"}})
				if err != nil {
					t.Error(err)
					return
				}
				defer ws.Close()
				for {
					kind, data, err := ws.ReadMessage()
					if err != nil || ws.WriteMessage(kind, data) != nil {
						return
					}
				}
			case "/api/rdp/test":
				w.Header().Set("Content-Type", "text/plain")
				_, _ = io.WriteString(w, r.Method+" "+r.URL.RawQuery+" ")
				_, _ = io.Copy(w, r.Body)
			case "/api/ssh/disconnect":
				panic(http.ErrAbortHandler)
			default:
				w.Header().Add("Set-Cookie", "agent=http")
				next.ServeHTTP(w, r)
			}
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	for deadline := time.Now().Add(6 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, ok := hub.Hub().GetPeer(node.NodeID); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent did not connect")
		}
	}
	for _, path := range []string{"dashboard", "system/capabilities"} {
		if body := request("GET", prefix+path, "", 200); !strings.Contains(body, "edge-version") {
			t.Fatal(body)
		}
	}
	for _, path := range []string{"auth/status", "fleet/nodes", "nodes/x/proxy/dashboard", "nginx/../dashboard", "nginx/%2e%2e/dashboard", "nginx/a%5cb"} {
		request("GET", prefix+path, "", 403)
	}
	if got := request("PATCH", prefix+"rdp/test?q=a%2Bb&x=1", "hello", 200); got != "PATCH q=a%2Bb&x=1 hello" {
		t.Fatal(got)
	}
	if body := request("GET", prefix+"ssh/disconnect", "", 502); !strings.Contains(body, `"error":"节点连接异常，请稍后重试"`) {
		t.Fatal(body)
	}

	for _, action := range []string{"logout", "revoke"} {
		headers := http.Header{"Cookie": {cookie.String()}, "Origin": {ts.URL}}
		var sockets []*websocket.Conn
		for _, path := range []string{"terminal/ws?shell=bash", "docker/containers/web/exec/ws?shell=%2Fbin%2Fsh"} {
			url := "ws" + strings.TrimPrefix(ts.URL, "http") + prefix + path
			ws, resp, err := websocket.DefaultDialer.Dial(url, headers)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			if resp.StatusCode != 101 || resp.Header.Get("Set-Cookie") != "" {
				t.Fatal("invalid upgrade response")
			}
			sockets = append(sockets, ws)
		}
		// Public logout without a valid session must not interrupt an admin's terminal.
		adminCookie := cookie
		cookie = nil
		request("POST", "/api/auth/logout", "", 200)
		cookie = adminCookie
		for _, ws := range sockets {
			_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
			for _, kind := range []int{websocket.TextMessage, websocket.BinaryMessage} {
				if err := ws.WriteMessage(kind, []byte("hello")); err != nil {
					t.Fatal(err)
				}
				if k, data, err := ws.ReadMessage(); err != nil || k != kind || string(data) != "hello" {
					t.Fatalf("bad echo: %d %q %v", k, data, err)
				}
			}
		}
		if action == "logout" {
			request("POST", "/api/auth/logout", "", 200)
			cookie = nil
		} else {
			request("POST", "/api/fleet/nodes/"+node.NodeID+"/revoke", "", 200)
		}
		for _, ws := range sockets {
			_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
			_, _, err = ws.ReadMessage()
			if e, ok := err.(net.Error); err == nil || (ok && e.Timeout()) {
				t.Fatalf("socket still open after %s: %v", action, err)
			}
		}
		if action == "logout" {
			request("GET", prefix+"dashboard", "", 401)
			request("POST", "/api/auth/login", login, 200)
		}
	}
}
