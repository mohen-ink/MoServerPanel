package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mohen-ink/MoServerPanel/internal/pty"
)

type bridgeTerminal struct {
	net.Conn
	resized chan [2]int
}

func (t *bridgeTerminal) Resize(cols, rows int) error {
	t.resized <- [2]int{cols, rows}
	return nil
}
func (t *bridgeTerminal) Wait(context.Context) (uint32, error) { return 0, nil }

func TestTerminalBridge(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	term := &bridgeTerminal{Conn: server, resized: make(chan [2]int, 1)}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveTerminal(w, r, func(cols, rows int) (pty.Terminal, error) {
			if cols != 96 || rows != 40 {
				t.Errorf("size %d x %d", cols, rows)
			}
			return term, nil
		})
	}))
	defer ts.Close()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/?cols=96&rows=40"
	if ws, resp, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {"https://other.invalid"}}); err == nil || resp == nil || resp.StatusCode != 403 {
		if ws != nil {
			ws.Close()
		}
		t.Fatal("cross-origin upgrade accepted", err)
	}
	ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {ts.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	deadline := time.Now().Add(3 * time.Second)
	_ = client.SetDeadline(deadline)
	_ = ws.SetReadDeadline(deadline)
	if err := ws.WriteJSON(wsTermMsg{Type: "resize", Cols: 90, Rows: 26}); err != nil {
		t.Fatal(err)
	}
	select {
	case size := <-term.resized:
		if size != [2]int{90, 26} {
			t.Fatal(size)
		}
	case <-time.After(time.Second):
		t.Fatal("no resize")
	}
	if err := ws.WriteJSON(wsTermMsg{Type: "input", Data: "pwd"}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if _, err = io.ReadFull(client, buf); err != nil || string(buf) != "pwd" {
		t.Fatal(string(buf), err)
	}
	if _, err = client.Write([]byte("output")); err != nil {
		t.Fatal(err)
	}
	if typ, b, err := ws.ReadMessage(); err != nil || typ != websocket.BinaryMessage || string(b) != "output" {
		t.Fatal(typ, string(b), err)
	}
	ws.Close()
	if _, err = client.Read(buf); err != io.EOF {
		t.Fatalf("terminal not closed: %v", err)
	}
}
