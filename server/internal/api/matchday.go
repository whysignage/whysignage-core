package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/matchday"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

const matchdayID = "com.whysignage.matchday"

var matchdayEngine = sync.OnceValues(matchday.NewEngine)
var matchdayGameID = regexp.MustCompile(`^match-[a-z2-7]{26}$`)

func (s *Server) registerMatchdayRoutes(mux *http.ServeMux) {
	const root = "/api/v1/plugins/matchday/games"
	mux.HandleFunc("POST "+root, s.requirePermission(rbac.PermPluginsManage, s.createMatchday))
	mux.HandleFunc("GET "+root+"/{game}", s.requirePermission(rbac.PermPluginsManage, s.getMatchday))
	mux.HandleFunc("POST "+root+"/{game}/commands", s.requirePermission(rbac.PermPluginsManage, s.commandMatchday))
	mux.HandleFunc("PUT "+root+"/{game}/devices/{device}", s.requirePermission(rbac.PermPluginsManage, s.assignMatchdayDevice))
	mux.HandleFunc("DELETE "+root+"/{game}/devices/{device}", s.requirePermission(rbac.PermPluginsManage, s.unassignMatchdayDevice))
	mux.HandleFunc("GET /api/v1/device/plugins/matchday/games/{game}", s.requireDevice(false, s.deviceMatchday))
}

func (s *Server) allowMatchday(w http.ResponseWriter, r *http.Request, ws string) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	p, err := s.repo.GetInstalledPlugin(r.Context(), ws, matchdayID)
	if err != nil || !p.Enabled || !p.VerifiedOfficial {
		writeError(w, http.StatusNotFound, "Matchday is not enabled")
		return false
	}
	if id := r.PathValue("game"); id != "" && !matchdayGameID.MatchString(id) {
		writeError(w, http.StatusNotFound, "match not found")
		return false
	}
	return true
}

func (s *Server) createMatchday(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	engine, err := matchdayEngine()
	if err != nil {
		writeError(w, 500, "Matchday engine unavailable")
		return
	}
	state, err := engine.New(r.Context(), time.Now())
	if err != nil {
		writeError(w, 500, "Matchday engine unavailable")
		return
	}
	id := "match-" + strings.ToLower(rand.Text())
	if err := s.repo.CreateMatchdayGame(r.Context(), ws, id, state); err != nil {
		writeError(w, 500, "could not save match")
		return
	}
	w.Header().Set("Location", "/api/v1/plugins/matchday/games/"+id)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "revision": 0})
}

func (s *Server) getMatchday(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	g, err := s.repo.GetMatchdayGame(r.Context(), ws, r.PathValue("game"))
	if err != nil {
		matchdayReadError(w, err)
		return
	}
	s.writeMatchdayView(w, r, g)
}

func (s *Server) deviceMatchday(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(ctxDevice).(*db.Device)
	if !s.allowMatchday(w, r, d.WorkspaceID) {
		return
	}
	g, err := s.repo.GetMatchdayGameForDevice(r.Context(), d.WorkspaceID, r.PathValue("game"), d.ID)
	if err != nil {
		matchdayReadError(w, err)
		return
	}
	s.writeMatchdayView(w, r, g)
}

func matchdayReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "match not found")
		return
	}
	writeError(w, 500, "could not read match")
}

func (s *Server) writeMatchdayView(w http.ResponseWriter, r *http.Request, g *db.MatchdayGame) {
	engine, err := matchdayEngine()
	if err != nil {
		writeError(w, 500, "Matchday engine unavailable")
		return
	}
	state, err := engine.View(r.Context(), g.State, time.Now())
	if err != nil {
		writeError(w, 500, "could not read match")
		return
	}
	writeJSON(w, 200, db.MatchdayGame{ID: g.ID, Revision: g.Revision, State: state, UpdatedAt: g.UpdatedAt})
}

func (s *Server) commandMatchday(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	var req struct {
		Revision *int64          `json:"revision"`
		Command  json.RawMessage `json:"command"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<10))
	if err != nil || decodeStrictJSON(body, &req) != nil || req.Revision == nil || *req.Revision < 0 {
		writeError(w, 400, "invalid Matchday request")
		return
	}
	// Logo assets, when wired, use a separate strictly scoped image pipeline.
	// This route does not accept a consumer-chosen asset reference.
	var kind struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(req.Command, &kind) != nil || kind.Type == "logo" {
		writeError(w, 400, "invalid Matchday command")
		return
	}
	g, err := s.repo.GetMatchdayGame(r.Context(), ws, r.PathValue("game"))
	if err != nil {
		matchdayReadError(w, err)
		return
	}
	if *req.Revision != g.Revision {
		writeError(w, 409, "match updated; reload before applying command")
		return
	}
	engine, err := matchdayEngine()
	if err != nil {
		writeError(w, 500, "Matchday engine unavailable")
		return
	}
	next, err := engine.Apply(r.Context(), g.State, req.Command, time.Now())
	if err != nil {
		var bad matchday.InvalidCommand
		if errors.As(err, &bad) {
			writeError(w, 400, bad.Error())
			return
		}
		writeError(w, 500, "could not apply match command")
		return
	}
	if err := s.repo.CompareAndSwapMatchdayGame(r.Context(), ws, g.ID, g.Revision, next); err != nil {
		if errors.Is(err, db.ErrMatchdayConflict) {
			writeError(w, 409, "match updated; reload before applying command")
			return
		}
		writeError(w, 500, "could not save match")
		return
	}
	g.State = next
	g.Revision++
	g.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.writeMatchdayView(w, r, g)
}

func (s *Server) assignMatchdayDevice(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	if err := s.repo.AssignMatchdayDevice(r.Context(), ws, r.PathValue("game"), r.PathValue("device")); err != nil {
		matchdayReadError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) unassignMatchdayDevice(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	if err := s.repo.UnassignMatchdayDevice(r.Context(), ws, r.PathValue("game"), r.PathValue("device")); err != nil {
		writeError(w, 500, "could not remove device")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
