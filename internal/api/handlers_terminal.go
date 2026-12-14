package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/mohen-ink/MoServerPanel/internal/pty"
)

var termUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		return strings.EqualFold(u.Host, r.Host)
	},
}

type wsTermMsg struct {
	Type string `json:"type"` // "input" or "resize"
	Data string `json:"data"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	shell := r.URL.Query().Get("shell")
	if shell == "" {
		shell = s.store.GetConfig().SSH.DefaultShell
	}
	serveTerminal(w, r, func(cols, rows int) (pty.Terminal, error) {
		return pty.Start(shell, cols, rows, pty.ResolveWorkDir(s.store.GetConfig().SSH.WorkDir))
	})
}

func serveTerminal(w http.ResponseWriter, r *http.Request, start func(int, int) (pty.Terminal, error)) {
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}

	ws, err := termUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	term, err := start(cols, rows)
	if err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte("Failed to start terminal: "+err.Error()+"\r\n"))
		return
	}
	defer term.Close()

	const timeout = 60 * time.Second
	renew := func(string) error { return ws.SetReadDeadline(time.Now().Add(timeout)) }
	_ = renew("")
	ws.SetPongHandler(renew)
	done := make(chan struct{}, 2)
	finished := func() { done <- struct{}{} }

	// PTY -> WebSocket
	go func() {
		defer finished()
		buf := make([]byte, 4096)
		for {
			n, err := term.Read(buf)
			if n > 0 {
				_ = ws.SetWriteDeadline(time.Now().Add(timeout))
				wErr := ws.WriteMessage(websocket.BinaryMessage, buf[:n])
				if wErr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// WebSocket -> PTY
	go func() {
		defer finished()
		for {
			msgType, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if msgType == websocket.TextMessage {
				var ctrl wsTermMsg
				if json.Unmarshal(data, &ctrl) == nil && ctrl.Type != "" {
					switch ctrl.Type {
					case "resize":
						_ = term.Resize(ctrl.Cols, ctrl.Rows)
					case "input":
						if ctrl.Data != "" {
							if _, err := term.Write([]byte(ctrl.Data)); err != nil {
								return
							}
						}
					}
					continue
				}
			}
			if _, err := term.Write(data); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(timeout / 3)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		}
	}
}
