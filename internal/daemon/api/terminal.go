package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/EiloPike/Tunno/internal/model"
	"github.com/gorilla/websocket"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		h := strings.ToLower(u.Hostname())
		return h == "127.0.0.1" || h == "localhost"
	},
}

type wsClientFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

func (h *Handler) handleTerminal(w http.ResponseWriter, r *http.Request) {
	if h.deps.Store == nil || h.deps.Connector == nil {
		writeError(w, http.StatusInternalServerError, "service not configured", "INTERNAL_ERROR")
		return
	}
	cws, err := h.deps.Store.GetConnectionWithSecret(r.PathValue("id"))
	if err != nil {
		writeMappedError(w, err)
		return
	}
	if cws.Type != model.ConnSSH {
		writeError(w, http.StatusBadRequest, "terminal is only supported for ssh connections", "BAD_REQUEST")
		return
	}

	cols, rows := 120, 30
	if v, err := strconv.Atoi(r.URL.Query().Get("cols")); err == nil && v > 0 && v < 1000 {
		cols = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("rows")); err == nil && v > 0 && v < 500 {
		rows = v
	}

	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	if tc, ok := ws.UnderlyingConn().(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	if h.deps.OnWSOpen != nil {
		h.deps.OnWSOpen()
	}
	if h.deps.OnWSClose != nil {
		defer h.deps.OnWSClose()
	}

	var writeMu sync.Mutex
	sendJSON := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.WriteJSON(v)
	}
	sendBinary := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.WriteMessage(websocket.BinaryMessage, b)
	}

	pty, err := h.deps.Connector.SSHOpenPTY(r.Context(), *cws, cols, rows, h.bastionResolver())
	if err != nil {
		_ = sendJSON(map[string]any{"type": "error", "message": err.Error()})
		return
	}
	defer pty.Close()

	// Optional native keystroke fast-path for macOS WKWebView.
	if termID := strings.TrimSpace(r.URL.Query().Get("term_id")); termID != "" {
		ch, stop := make(chan []byte, 512), make(chan struct{})
		h.ptyMu.Lock()
		if h.activePTYs == nil {
			h.activePTYs = make(map[string]chan []byte)
		}
		h.activePTYs[termID] = ch
		h.ptyMu.Unlock()
		defer func() {
			h.ptyMu.Lock()
			if h.activePTYs[termID] == ch {
				delete(h.activePTYs, termID)
			}
			h.ptyMu.Unlock()
			close(stop)
		}()
		go func() {
			for {
				select {
				case <-stop:
					return
				case b := <-ch:
					if len(b) > 0 {
						_, _ = pty.Write(b)
					}
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32*1024)
		for {
			n, readErr := pty.Read(buf)
			if n > 0 && sendBinary(buf[:n]) != nil {
				return
			}
			if readErr != nil {
				if readErr != io.EOF {
					_ = sendJSON(map[string]any{"type": "error", "message": readErr.Error()})
				}
				break
			}
		}
		exitCode := 0
		if pty.Wait() != nil {
			exitCode = 1
		}
		_ = sendJSON(map[string]any{"type": "exit", "code": exitCode})
	}()

	for {
		msgType, payload, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if msgType == websocket.BinaryMessage {
			if len(payload) > 0 {
				if _, err := pty.Write(payload); err != nil {
					_ = sendJSON(map[string]any{"type": "error", "message": err.Error()})
					break
				}
			}
			continue
		}
		var frame wsClientFrame
		if json.Unmarshal(payload, &frame) != nil {
			continue
		}
		switch frame.Type {
		case "input":
			if frame.Data != "" {
				if _, err := pty.Write([]byte(frame.Data)); err != nil {
					_ = sendJSON(map[string]any{"type": "error", "message": err.Error()})
					break
				}
			}
		case "resize":
			if frame.Cols > 0 && frame.Rows > 0 {
				_ = pty.Resize(frame.Cols, frame.Rows)
			}
		}
	}

	_ = pty.Close()
	<-done
}

// WritePTY enqueues raw input bytes directly to an active PTY session by termID.
func (h *Handler) WritePTY(termID string, data []byte) bool {
	if termID == "" || len(data) == 0 {
		return false
	}
	h.ptyMu.RLock()
	ch := h.activePTYs[termID]
	h.ptyMu.RUnlock()
	if ch == nil {
		return false
	}
	cp := append([]byte(nil), data...)
	select {
	case ch <- cp:
		return true
	default:
		return false
	}
}
