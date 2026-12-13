package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/matchday"
)

var matchdayLogoID = regexp.MustCompile(`^\d{1,15}-[0-9a-f]{32}\.png$`)

func (s *Server) graphicsMatchday(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1010000))
	var req struct {
		Revision *int64             `json:"revision"`
		Theme    json.RawMessage    `json:"theme"`
		Uploads  map[string]*string `json:"uploads"`
	}
	if err != nil || decodeStrictJSON(body, &req) != nil || req.Revision == nil || *req.Revision < 0 || len(req.Uploads) > 3 {
		writeError(w, 400, "invalid graphics")
		return
	}
	g, err := s.repo.GetMatchdayGame(r.Context(), ws, r.PathValue("game"))
	if err != nil {
		matchdayReadError(w, err)
		return
	}
	if *req.Revision != g.Revision {
		writeError(w, 409, "match updated; reload before applying graphics")
		return
	}
	logos := map[string]*db.MatchdayLogo{}
	keys := map[string]*string{}
	for slot, b64 := range req.Uploads {
		if slot != "homeLogo" && slot != "awayLogo" && slot != "sponsorLogo" {
			writeError(w, 400, "invalid logo slot")
			return
		}
		if b64 == nil {
			logos[slot] = nil
			keys[slot] = nil
			continue
		}
		if len(*b64) > base64.StdEncoding.EncodedLen(matchday.MaxLogoBytes) {
			writeError(w, 400, "logo too large")
			return
		}
		data, err := base64.StdEncoding.Strict().DecodeString(*b64)
		if err != nil {
			writeError(w, 400, "invalid logo")
			return
		}
		safe, err := matchday.NormalizePNG(data)
		if err != nil {
			writeError(w, 400, "invalid logo")
			return
		}
		sum := sha256.Sum256(safe)
		id := fmt.Sprintf("%d-%x.png", g.Revision+1, sum[:16])
		logos[slot] = &db.MatchdayLogo{ID: id, PNG: safe}
		keys[slot] = &id
	}
	engine, err := matchdayEngine()
	if err != nil {
		writeError(w, 500, "Matchday engine unavailable")
		return
	}
	next, err := engine.ApplyGraphics(r.Context(), g.State, req.Theme, keys, time.Now())
	if err != nil {
		var invalid matchday.InvalidCommand
		if errors.As(err, &invalid) {
			writeError(w, 400, invalid.Error())
			return
		}
		writeError(w, 500, "could not save graphics")
		return
	}
	if err := s.repo.SaveMatchdayGraphics(r.Context(), ws, g.ID, g.Revision, next, logos); err != nil {
		if errors.Is(err, db.ErrMatchdayConflict) {
			writeError(w, 409, "match updated; reload before applying graphics")
			return
		}
		writeError(w, 500, "could not save graphics")
		return
	}
	g.State = next
	g.Revision++
	g.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.writeMatchdayView(w, r, g)
}

func deliverMatchdayPNG(w http.ResponseWriter, png []byte, err error) {
	if err != nil {
		matchdayReadError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(png)
}

func (s *Server) operatorMatchdayLogo(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	if !s.allowMatchday(w, r, ws) {
		return
	}
	logo := r.PathValue("logo")
	if !matchdayLogoID.MatchString(logo) {
		writeError(w, 404, "logo not found")
		return
	}
	png, err := s.repo.ReadMatchdayLogo(r.Context(), ws, r.PathValue("game"), logo)
	deliverMatchdayPNG(w, png, err)
}

func (s *Server) deviceMatchdayLogo(w http.ResponseWriter, r *http.Request) {
	d := r.Context().Value(ctxDevice).(*db.Device)
	if !s.allowMatchday(w, r, d.WorkspaceID) {
		return
	}
	logo := r.PathValue("logo")
	if !matchdayLogoID.MatchString(logo) {
		writeError(w, 404, "logo not found")
		return
	}
	png, err := s.repo.ReadMatchdayLogoForDevice(r.Context(), d.WorkspaceID, r.PathValue("game"), logo, d.ID)
	deliverMatchdayPNG(w, png, err)
}
