package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// A fresh group per installation. Only the controller playlist receives the
// write capability. Visitor QR links contain neither capability nor group ID.
type screenGroups struct {
	sync.Mutex
	selections map[string]screenChoice
}
type screenChoice struct {
	Route       int       `json:"route"`
	Destination string    `json:"destination,omitempty"`
	Expires     time.Time `json:"-"`
}

func (s *Server) screenWriter(group string) string {
	h := hmac.New(sha256.New, s.jwtSecret)
	h.Write([]byte("whysignage/screen-group/write/v1/" + group))
	return hex.EncodeToString(h.Sum(nil))
}
func (s *Server) createScreenGroup(w http.ResponseWriter, r *http.Request) {
	var b [16]byte
	rand.Read(b[:])
	group := hex.EncodeToString(b[:])
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]string{"group": group, "writer": s.screenWriter(group)})
}
func (s *Server) screenSelection(w http.ResponseWriter, r *http.Request) {
	group := r.PathValue("group")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := hex.DecodeString(group); len(group) != 32 || err != nil {
		http.NotFound(w, r)
		return
	}
	g := &s.screenGroups
	now := time.Now()
	if r.Method == http.MethodPost {
		if !hmac.Equal([]byte(r.Header.Get("X-Screen-Writer")), []byte(s.screenWriter(group))) {
			writeError(w, 403, "Controller required")
			return
		}
		var in struct {
			Route       *int   `json:"route"`
			Destination string `json:"destination"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in) != nil || in.Route == nil || *in.Route < 0 || *in.Route > 10000 || len(in.Destination) > 256 {
			writeError(w, 400, "Invalid selection")
			return
		}
		g.Lock()
		if g.selections == nil {
			g.selections = make(map[string]screenChoice)
		}
		for key, v := range g.selections {
			if !now.Before(v.Expires) {
				delete(g.selections, key)
			}
		}
		g.selections[group] = screenChoice{*in.Route, in.Destination, now.Add(2 * time.Minute)}
		g.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	g.Lock()
	choice := g.selections[group]
	if !now.Before(choice.Expires) {
		delete(g.selections, group)
		choice = screenChoice{}
	}
	g.Unlock()
	writeJSON(w, 200, choice)
}
