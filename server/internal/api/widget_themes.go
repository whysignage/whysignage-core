package api

import (
	"context"
	"encoding/json"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"io"
	"net/http"
	"strings"
	"time"
)

type widgetProfile struct {
	Base  pluginTheme            `json:"base"`
	Sites map[string]pluginTheme `json:"sites"`
}
type widgetSettings struct {
	Revision int64          `json:"revision"`
	Default  *widgetProfile `json:"default,omitempty"`
	Seasonal *widgetProfile `json:"seasonal,omitempty"`
	Start    *time.Time     `json:"start,omitempty"`
	End      *time.Time     `json:"end,omitempty"`
}

func (c widgetSettings) valid() bool {
	if c.Revision < 0 || c.Seasonal != nil && (c.Start == nil || c.End == nil || !c.Start.Before(*c.End)) {
		return false
	}
	for _, p := range []*widgetProfile{c.Default, c.Seasonal} {
		if p == nil {
			continue
		}
		if !p.Base.valid() || len(p.Sites) > 32 {
			return false
		}
		for k, t := range p.Sites {
			if strings.TrimSpace(k) == "" || len(k) > 128 || !t.valid() {
				return false
			}
		}
	}
	return true
}
func (c widgetSettings) profile(at time.Time) *widgetProfile {
	if c.Seasonal != nil && c.Start != nil && c.End != nil && !at.Before(*c.Start) && at.Before(*c.End) {
		return c.Seasonal
	}
	return c.Default
}
func (s *Server) widgetThemes(w http.ResponseWriter, r *http.Request) {
	ws := r.Context().Value(ctxUserClaims).(*UserClaims).WorkspaceID
	w.Header().Set("Cache-Control", "private, no-store")
	var c widgetSettings
	if r.Method == "PUT" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		d.DisallowUnknownFields()
		if d.Decode(&c) != nil || d.Decode(&struct{}{}) != io.EOF || !c.valid() {
			writeError(w, 400, "Invalid theme, dates or contrast")
			return
		}
		raw, _ := json.Marshal(c)
		ok, err := s.repo.SaveWidgetThemes(r.Context(), ws, string(raw), c.Revision)
		if err != nil {
			writeError(w, 500, "Could not save theme")
			return
		}
		if !ok {
			writeError(w, 409, "Theme changed. Reload before saving")
			return
		}
		c.Revision++
	} else {
		raw, rev, err := s.repo.WidgetThemes(r.Context(), ws)
		if err != nil || json.Unmarshal([]byte(raw), &c) != nil {
			writeError(w, 500, "Could not load theme")
			return
		}
		c.Revision = rev
	}
	writeJSON(w, 200, c)
}

func (s *Server) themedWidget(r *http.Request, ws, deviceID, pluginID string, raw []byte, official bool) []byte {
	if pluginID == "com.whysignage.emergency-override" {
		return raw
	}
	var dev *db.Device
	if deviceID != "" {
		d, err := s.repo.GetDevice(r.Context(), deviceID)
		if err != nil || d.WorkspaceID != ws {
			return raw
		}
		dev = d
	}
	t := s.manifestWidgetTheme(r.Context(), ws, dev)
	if t == nil {
		return raw
	}
	return applyPluginTheme(raw, *t, official)
}

func (s *Server) manifestWidgetTheme(ctx context.Context, ws string, dev *db.Device) *pluginTheme {
	raw, _, err := s.repo.WidgetThemes(ctx, ws)
	var c widgetSettings
	if err != nil || json.Unmarshal([]byte(raw), &c) != nil {
		return nil
	}
	p := c.profile(time.Now())
	if p == nil {
		return nil
	}
	t := p.Base
	if dev != nil && dev.WorkspaceID == ws {
		if site, ok := p.Sites[dev.GroupID]; ok {
			t = site
		}
		if site, ok := p.Sites[dev.LocationLabel]; ok {
			t = site
		}
	}
	if !t.valid() {
		return nil
	}
	return &t
}
