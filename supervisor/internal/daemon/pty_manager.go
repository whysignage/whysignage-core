package daemon

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type ptySession struct {
	id      string
	mu      sync.Mutex
	buf     bytes.Buffer
	closed  bool
	writeFn func([]byte) error
	reszFn  func(rows, cols int) error
	closeFn func() error
}

func (p *ptySession) appendOutput(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.buf.Len()+len(chunk) > 256*1024 {
		existing := p.buf.Bytes()
		keep := len(existing) / 2
		p.buf.Reset()
		if keep > 0 {
			p.buf.Write(existing[len(existing)-keep:])
		}
	}
	p.buf.Write(chunk)
}

func (p *ptySession) drainOutput() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.buf.String()
	p.buf.Reset()
	return out, p.closed
}

// OpenPTYSession spawns a real interactive PTY shell session (or piped interactive shell on Windows).
func (cs *CacheServer) OpenPTYSession(rows, cols int) (string, error) {
	if rows <= 0 {
		rows = 24
	}
	if cols <= 0 {
		cols = 80
	}
	sid := "pty-" + uuid.NewString()[:8]
	sess := &ptySession{id: sid}
	writeFn, reszFn, closeFn, reader, waitFn, err := startInteractivePTY(rows, cols)
	if err != nil {
		return "", err
	}
	sess.writeFn = writeFn
	sess.reszFn = reszFn
	sess.closeFn = closeFn

	cs.mu.Lock()
	if cs.ptySessions == nil {
		cs.ptySessions = make(map[string]*ptySession)
	}
	cs.ptySessions[sid] = sess
	cs.mu.Unlock()

	go func() {
		tmp := make([]byte, 4096)
		for {
			n, rErr := reader.Read(tmp)
			if n > 0 {
				sess.appendOutput(tmp[:n])
			}
			if rErr != nil {
				break
			}
		}
		if waitFn != nil {
			_ = waitFn()
		}
		sess.mu.Lock()
		sess.closed = true
		sess.mu.Unlock()
	}()

	cs.RecordLog("info", "pty", "opened interactive PTY session "+sid)
	return sid, nil
}

func (cs *CacheServer) WritePTY(sessionID, data string) error {
	cs.mu.RLock()
	sess := cs.ptySessions[strings.TrimSpace(sessionID)]
	cs.mu.RUnlock()
	if sess == nil {
		return io.EOF
	}
	return sess.writeFn([]byte(data))
}

func (cs *CacheServer) ResizePTY(sessionID string, rows, cols int) error {
	cs.mu.RLock()
	sess := cs.ptySessions[strings.TrimSpace(sessionID)]
	cs.mu.RUnlock()
	if sess == nil || sess.reszFn == nil {
		return nil
	}
	return sess.reszFn(rows, cols)
}

func (cs *CacheServer) PollPTY(sessionID string) (string, bool, bool) {
	cs.mu.RLock()
	sess := cs.ptySessions[strings.TrimSpace(sessionID)]
	cs.mu.RUnlock()
	if sess == nil {
		return "", true, false
	}
	out, closed := sess.drainOutput()
	return out, closed, true
}

func (cs *CacheServer) ClosePTYSession(sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	cs.mu.Lock()
	sess := cs.ptySessions[sid]
	delete(cs.ptySessions, sid)
	cs.mu.Unlock()
	if sess == nil {
		return false
	}
	if sess.closeFn != nil {
		_ = sess.closeFn()
	}
	cs.RecordLog("info", "pty", "closed PTY session "+sid)
	return true
}

func (cs *CacheServer) handlePTYOpen(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("WHYSIGNAGE_DISABLE_REMOTE_SHELL") == "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "remote shell disabled by local policy (WHYSIGNAGE_DISABLE_REMOTE_SHELL=1)"})
		return
	}
	var req struct {
		Rows int `json:"rows"`
		Cols int `json:"cols"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	sid, err := cs.OpenPTYSession(req.Rows, req.Cols)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"session_id": sid})
}

func (cs *CacheServer) handlePTYInput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Data      string `json:"data"`
		DataB64   string `json:"data_b64"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	payload := req.Data
	if req.DataB64 != "" {
		if raw, decErr := base64.StdEncoding.DecodeString(req.DataB64); decErr == nil {
			payload = string(raw)
		}
	}
	if err := cs.WritePTY(req.SessionID, payload); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (cs *CacheServer) handlePTYResize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Rows      int    `json:"rows"`
		Cols      int    `json:"cols"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	_ = cs.ResizePTY(req.SessionID, req.Rows, req.Cols)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (cs *CacheServer) handlePTYPoll(w http.ResponseWriter, r *http.Request) {
	sid := r.URL.Query().Get("session_id")
	out, closed, ok := cs.PollPTY(sid)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pty session not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sid,
		"output":     out,
		"closed":     closed,
	})
}

func (cs *CacheServer) handlePTYClose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	closed := cs.ClosePTYSession(req.SessionID)
	writeJSON(w, http.StatusOK, map[string]bool{"closed": closed})
}

func collectOSLogs(ctx context.Context, lines int) string {
	if lines <= 0 || lines > 500 {
		lines = 100
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		if p, err := exec.LookPath("journalctl"); err == nil {
			if out, rErr := exec.CommandContext(cmdCtx, p, "-n", strconv.Itoa(lines), "--no-pager").CombinedOutput(); rErr == nil {
				return string(out)
			}
		}
	case "darwin":
		if p, err := exec.LookPath("log"); err == nil {
			if out, rErr := exec.CommandContext(cmdCtx, p, "show", "--last", "5m", "--style", "compact").CombinedOutput(); rErr == nil {
				return string(out)
			}
		}
	case "windows":
		if p, err := exec.LookPath("wevtutil"); err == nil {
			if out, rErr := exec.CommandContext(cmdCtx, p, "qe", "Application", "/c:"+strconv.Itoa(lines), "/f:text").CombinedOutput(); rErr == nil {
				return string(out)
			}
		}
	}
	return ""
}
