package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

func (s *Server) handleListOpsSheets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	list, err := s.repo.ListOpsSheetsFeeds(r.Context(), claims.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateOpsSheets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	if !s.requireEntitlement(w, r, claims.WorkspaceID, "sheets-sync:base") {
		return
	}
	var req struct {
		Name               string           `json:"name"`
		Slug               string           `json:"slug"`
		SourceURL          string           `json:"source_url"`
		SourceFormat       string           `json:"source_format"`
		AuthHeader         string           `json:"auth_header"`
		ThemePreset        string           `json:"theme_preset"`
		HideOutOfStock     *bool            `json:"hide_out_of_stock"`
		StockColumn        string           `json:"stock_column"`
		RefreshIntervalSec int              `json:"refresh_interval_sec"`
		PaginationSec      int              `json:"pagination_sec"`
		ColumnMapping      map[string]any   `json:"column_mapping"`
		ConditionalRules   []map[string]any `json:"conditional_rules"`
		CustomCSS          string           `json:"custom_css"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.SourceURL) == "" {
		writeError(w, http.StatusBadRequest, "name and source_url are required")
		return
	}
	if err := netguard.ValidateURL(req.SourceURL, netguard.AllowPrivateURLs()); err != nil {
		writeError(w, http.StatusBadRequest, "blocked source_url: "+err.Error())
		return
	}
	needsPro := strings.TrimSpace(req.AuthHeader) != "" || len(req.ConditionalRules) > 0
	if needsPro && !s.requireEntitlement(w, r, claims.WorkspaceID, "sheets-sync:private_oauth_and_rules") {
		return
	}

	hide := true
	if req.HideOutOfStock != nil {
		hide = *req.HideOutOfStock
	}
	f := &db.OpsSheetsFeed{
		WorkspaceID:        claims.WorkspaceID,
		Name:               strings.TrimSpace(req.Name),
		Slug:               req.Slug,
		SourceURL:          strings.TrimSpace(req.SourceURL),
		SourceFormat:       strings.ToLower(strings.TrimSpace(req.SourceFormat)),
		ThemePreset:        strings.TrimSpace(req.ThemePreset),
		HideOutOfStock:     hide,
		StockColumn:        strings.TrimSpace(req.StockColumn),
		RefreshIntervalSec: req.RefreshIntervalSec,
		PaginationSec:      req.PaginationSec,
		ColumnMapping:      req.ColumnMapping,
		ConditionalRules:   req.ConditionalRules,
		CustomCSS:          req.CustomCSS,
	}
	if err := s.repo.CreateOpsSheetsFeed(r.Context(), f); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.AuthHeader) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "sheets:"+f.ID, req.AuthHeader)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		f.AuthHeaderEnc = enc
		_ = s.repo.UpdateOpsSheetsFeed(r.Context(), f)
	}
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleUpdateOpsSheets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	existing, err := s.repo.GetOpsSheetsFeed(r.Context(), id)
	if err != nil || existing == nil || existing.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "sheets feed not found")
		return
	}
	var req struct {
		Name               string           `json:"name"`
		SourceURL          string           `json:"source_url"`
		SourceFormat       string           `json:"source_format"`
		AuthHeader         string           `json:"auth_header"`
		ThemePreset        string           `json:"theme_preset"`
		HideOutOfStock     *bool            `json:"hide_out_of_stock"`
		StockColumn        string           `json:"stock_column"`
		RefreshIntervalSec int              `json:"refresh_interval_sec"`
		PaginationSec      int              `json:"pagination_sec"`
		ColumnMapping      map[string]any   `json:"column_mapping"`
		ConditionalRules   []map[string]any `json:"conditional_rules"`
		CustomCSS          string           `json:"custom_css"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.SourceURL) != "" {
		if err := netguard.ValidateURL(req.SourceURL, netguard.AllowPrivateURLs()); err != nil {
			writeError(w, http.StatusBadRequest, "blocked source_url: "+err.Error())
			return
		}
		existing.SourceURL = strings.TrimSpace(req.SourceURL)
	}
	if strings.TrimSpace(req.AuthHeader) != "" || len(req.ConditionalRules) > 0 {
		if !s.requireEntitlement(w, r, claims.WorkspaceID, "sheets-sync:private_oauth_and_rules") {
			return
		}
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if req.SourceFormat != "" {
		existing.SourceFormat = strings.ToLower(strings.TrimSpace(req.SourceFormat))
	}
	if req.ThemePreset != "" {
		existing.ThemePreset = strings.TrimSpace(req.ThemePreset)
	}
	if req.HideOutOfStock != nil {
		existing.HideOutOfStock = *req.HideOutOfStock
	}
	if req.StockColumn != "" {
		existing.StockColumn = strings.TrimSpace(req.StockColumn)
	}
	if req.RefreshIntervalSec >= 30 {
		existing.RefreshIntervalSec = req.RefreshIntervalSec
	}
	if req.PaginationSec >= 3 {
		existing.PaginationSec = req.PaginationSec
	}
	if req.ColumnMapping != nil {
		existing.ColumnMapping = req.ColumnMapping
	}
	if req.ConditionalRules != nil {
		existing.ConditionalRules = req.ConditionalRules
	}
	if req.CustomCSS != "" {
		existing.CustomCSS = req.CustomCSS
	}
	if strings.TrimSpace(req.AuthHeader) != "" {
		enc, err := workers.EncryptAESVaultSecret(s.jwtSecret, claims.WorkspaceID, "sheets:"+existing.ID, req.AuthHeader)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		existing.AuthHeaderEnc = enc
	}
	if err := s.repo.UpdateOpsSheetsFeed(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteOpsSheets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	if err := s.repo.DeleteOpsSheetsFeed(r.Context(), id, claims.WorkspaceID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncOpsSheets(w http.ResponseWriter, r *http.Request) {
	claims := r.Context().Value(ctxUserClaims).(*UserClaims)
	id := r.PathValue("id")
	f, err := s.repo.GetOpsSheetsFeed(r.Context(), id)
	if err != nil || f == nil || f.WorkspaceID != claims.WorkspaceID {
		writeError(w, http.StatusNotFound, "sheets feed not found")
		return
	}
	changed, err := s.syncSheetsFeed(r.Context(), f)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"feed":  f,
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"feed":           f,
		"changed":        changed,
		"row_count":      len(f.CachedRows),
		"payload_sha256": f.PayloadSHA256,
	})
}

func (s *Server) syncSheetsFeed(ctx context.Context, f *db.OpsSheetsFeed) (bool, error) {
	headers := map[string]string{}
	if strings.TrimSpace(f.AuthHeaderEnc) != "" {
		dec, err := workers.DecryptAESVaultSecret(s.jwtSecret, f.WorkspaceID, "sheets:"+f.ID, f.AuthHeaderEnc)
		if err == nil && strings.TrimSpace(dec) != "" {
			if k, v, ok := strings.Cut(dec, ":"); ok && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(dec)), "bearer ") {
				headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
			} else {
				headers["Authorization"] = strings.TrimSpace(dec)
			}
		}
	}
	raw, code, _, err := s.safeFetchURL(ctx, f.SourceURL, headers)
	if err != nil || code >= 400 {
		msg := fmt.Sprintf("fetch status %d", code)
		if err != nil {
			msg = err.Error()
		}
		f.LastError = msg
		_ = s.repo.UpdateOpsSheetsFeed(ctx, f)
		return false, fmt.Errorf("sheets sync failed: %s", msg)
	}

	rows, err := parseSheetPayload(raw, f.SourceFormat)
	if err != nil {
		f.LastError = err.Error()
		_ = s.repo.UpdateOpsSheetsFeed(ctx, f)
		return false, err
	}

	// Enforce starter row cap (200) unless business/self-hosted unlocked
	hasPro, _ := s.checkFeatureAllowed(ctx, f.WorkspaceID, "sheets-sync:private_oauth_and_rules")
	rows = filterAndMapSheetRows(rows, f, hasPro)
	if !hasPro && len(rows) > 200 {
		rows = rows[:200]
	}

	digest := sha256JSON(rows)
	f.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
	f.LastError = ""
	if digest == f.PayloadSHA256 && len(f.CachedRows) == len(rows) {
		_ = s.repo.UpdateOpsSheetsFeed(ctx, f)
		return false, nil
	}
	f.CachedRows = rows
	f.PayloadSHA256 = digest
	if err := s.repo.UpdateOpsSheetsFeed(ctx, f); err != nil {
		return false, err
	}
	s.hub.BroadcastWorkspace(f.WorkspaceID, "ops_sheets_updated", map[string]any{
		"id":             f.ID,
		"slug":           f.Slug,
		"payload_sha256": digest,
		"row_count":      len(rows),
	})
	s.hub.BroadcastWorkspace(f.WorkspaceID, "manifest_update", map[string]any{"reason": "ops_sheets_updated"})
	return true, nil
}

func parseSheetPayload(raw []byte, format string) ([]map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "xlsx":
		return parseXLSXRows(raw)
	case "gsheets", "json":
		if strings.HasPrefix(string(trimmed), "/*O_o*/") || strings.Contains(string(trimmed), "google.visualization.Query.setResponse(") {
			return parseGoogleSheetsGViz(trimmed)
		}
		if len(trimmed) > 0 && (trimmed[0] == '[' || trimmed[0] == '{') {
			return parseJSONRows(trimmed)
		}
	}
	if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' {
		return parseXLSXRows(raw)
	}
	if strings.Contains(string(trimmed), "google.visualization.Query.setResponse(") {
		return parseGoogleSheetsGViz(trimmed)
	}
	return parseCSVRows(raw)
}

func parseCSVRows(raw []byte) ([]map[string]any, error) {
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return []map[string]any{}, nil
	}
	headers := make([]string, len(recs[0]))
	for i, h := range recs[0] {
		clean := strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		if clean == "" {
			clean = fmt.Sprintf("col_%d", i+1)
		}
		headers[i] = clean
	}
	out := make([]map[string]any, 0, len(recs)-1)
	for _, r := range recs[1:] {
		row := make(map[string]any, len(headers))
		nonEmpty := false
		for i, h := range headers {
			val := ""
			if i < len(r) {
				val = strings.TrimSpace(r[i])
			}
			if val != "" {
				nonEmpty = true
			}
			row[h] = val
		}
		if nonEmpty {
			out = append(out, row)
		}
	}
	return out, nil
}

func parseJSONRows(raw []byte) ([]map[string]any, error) {
	var arr []map[string]any
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr, nil
	}
	var obj struct {
		Rows []map[string]any `json:"rows"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	if len(obj.Rows) > 0 {
		return obj.Rows, nil
	}
	return obj.Data, nil
}

func parseGoogleSheetsGViz(raw []byte) ([]map[string]any, error) {
	start := bytes.IndexByte(raw, '{')
	end := bytes.LastIndexByte(raw, '}')
	if start < 0 || end <= start {
		return nil, fmt.Errorf("invalid gviz payload")
	}
	var doc struct {
		Table struct {
			Cols []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"cols"`
			Rows []struct {
				C []struct {
					V any    `json:"v"`
					F string `json:"f"`
				} `json:"c"`
			} `json:"rows"`
		} `json:"table"`
	}
	if err := json.Unmarshal(raw[start:end+1], &doc); err != nil {
		return nil, err
	}
	headers := make([]string, len(doc.Table.Cols))
	for i, c := range doc.Table.Cols {
		lbl := strings.TrimSpace(c.Label)
		if lbl == "" {
			lbl = strings.TrimSpace(c.ID)
		}
		if lbl == "" {
			lbl = fmt.Sprintf("col_%d", i+1)
		}
		headers[i] = lbl
	}
	out := make([]map[string]any, 0, len(doc.Table.Rows))
	for _, r := range doc.Table.Rows {
		row := make(map[string]any, len(headers))
		for i, h := range headers {
			if i < len(r.C) {
				if r.C[i].F != "" {
					row[h] = r.C[i].F
				} else if r.C[i].V != nil {
					row[h] = r.C[i].V
				} else {
					row[h] = ""
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

var xlsxCellColRe = regexp.MustCompile(`^([A-Z]+)`)

func xlsxColIndex(ref string) int {
	m := xlsxCellColRe.FindStringSubmatch(strings.ToUpper(ref))
	if len(m) < 2 {
		return 0
	}
	col := 0
	for _, ch := range m[1] {
		col = col*26 + int(ch-'A'+1)
	}
	return col - 1
}

// parseXLSXRows decodes standard OOXML .xlsx spreadsheets using stdlib archive/zip + encoding/xml.
func parseXLSXRows(raw []byte) ([]map[string]any, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	var sharedStrings []string
	var sheetBytes []byte

	for _, f := range zr.File {
		switch f.Name {
		case "xl/sharedStrings.xml":
			rc, oErr := f.Open()
			if oErr != nil {
				return nil, oErr
			}
			b, _ := io.ReadAll(io.LimitReader(rc, opsMaxFetchBytes))
			_ = rc.Close()
			var sst struct {
				SI []struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"si"`
			}
			if xml.Unmarshal(b, &sst) == nil {
				for _, si := range sst.SI {
					if si.T != "" || len(si.R) == 0 {
						sharedStrings = append(sharedStrings, si.T)
					} else {
						var joined strings.Builder
						for _, run := range si.R {
							joined.WriteString(run.T)
						}
						sharedStrings = append(sharedStrings, joined.String())
					}
				}
			}
		case "xl/worksheets/sheet1.xml":
			rc, oErr := f.Open()
			if oErr != nil {
				return nil, oErr
			}
			sheetBytes, _ = io.ReadAll(io.LimitReader(rc, opsMaxFetchBytes))
			_ = rc.Close()
		}
	}
	if len(sheetBytes) == 0 {
		return nil, fmt.Errorf("missing xl/worksheets/sheet1.xml in xlsx")
	}

	var ws struct {
		Rows []struct {
			Cells []struct {
				R  string `xml:"r,attr"`
				T  string `xml:"t,attr"`
				V  string `xml:"v"`
				IS struct {
					T string `xml:"t"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheetBytes, &ws); err != nil {
		return nil, err
	}
	if len(ws.Rows) == 0 {
		return []map[string]any{}, nil
	}

	resolveRow := func(idx int) []string {
		cells := ws.Rows[idx].Cells
		maxCol := len(cells)
		for _, c := range cells {
			if ci := xlsxColIndex(c.R); ci+1 > maxCol {
				maxCol = ci + 1
			}
		}
		vals := make([]string, maxCol)
		for pos, c := range cells {
			ci := pos
			if c.R != "" {
				ci = xlsxColIndex(c.R)
			}
			if ci < 0 || ci >= len(vals) {
				continue
			}
			val := strings.TrimSpace(c.V)
			switch c.T {
			case "s":
				if si, err := strconv.Atoi(val); err == nil && si >= 0 && si < len(sharedStrings) {
					val = sharedStrings[si]
				}
			case "inlineStr":
				val = strings.TrimSpace(c.IS.T)
			}
			vals[ci] = val
		}
		return vals
	}

	headers := resolveRow(0)
	for i := range headers {
		if strings.TrimSpace(headers[i]) == "" {
			headers[i] = fmt.Sprintf("col_%d", i+1)
		}
	}
	out := make([]map[string]any, 0, len(ws.Rows)-1)
	for rIdx := 1; rIdx < len(ws.Rows); rIdx++ {
		vals := resolveRow(rIdx)
		row := make(map[string]any, len(headers))
		nonEmpty := false
		for i, h := range headers {
			v := ""
			if i < len(vals) {
				v = vals[i]
			}
			if v != "" {
				nonEmpty = true
			}
			row[h] = v
		}
		if nonEmpty {
			out = append(out, row)
		}
	}
	return out, nil
}

func isOutOfStockVal(v any) bool {
	s := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", v)))
	switch s {
	case "esaurito", "out_of_stock", "out of stock", "sold_out", "sold out", "0", "false", "no", "non disponibile", "unavailable":
		return true
	}
	return false
}

func filterAndMapSheetRows(rows []map[string]any, f *db.OpsSheetsFeed, allowRules bool) []map[string]any {
	stockCol := strings.TrimSpace(f.StockColumn)
	if stockCol == "" {
		stockCol = "stato"
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if f.HideOutOfStock {
			blocked := false
			for k, v := range r {
				if strings.EqualFold(strings.TrimSpace(k), stockCol) && isOutOfStockVal(v) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
		}
		mapped := make(map[string]any, len(r))
		for k, v := range r {
			mapped[k] = v
		}
		for canonical, srcColRaw := range f.ColumnMapping {
			srcCol, _ := srcColRaw.(string)
			if srcCol != "" {
				if v, ok := r[srcCol]; ok {
					mapped[canonical] = v
				}
			}
		}
		if allowRules && len(f.ConditionalRules) > 0 {
			for _, rule := range f.ConditionalRules {
				col, _ := rule["column"].(string)
				op, _ := rule["operator"].(string)
				threshold := fmt.Sprintf("%v", rule["value"])
				badge, _ := rule["badge"].(string)
				highlight, _ := rule["highlight_color"].(string)
				if col == "" {
					continue
				}
				valStr := fmt.Sprintf("%v", mapped[col])
				matched := false
				if op == "gt" || op == "gte" {
					fv, err1 := strconv.ParseFloat(valStr, 64)
					ft, err2 := strconv.ParseFloat(threshold, 64)
					if err1 == nil && err2 == nil {
						matched = (op == "gt" && fv > ft) || (op == "gte" && fv >= ft)
					}
				} else if op == "eq" {
					matched = strings.EqualFold(strings.TrimSpace(valStr), strings.TrimSpace(threshold))
				}
				if matched {
					if highlight != "" {
						mapped["_highlight_color"] = highlight
					}
					if badge != "" {
						mapped["_rule_badge"] = badge
					}
				}
			}
		}
		out = append(out, mapped)
	}
	return out
}

func (s *Server) handlePublicOpsSheetsData(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	f, err := s.repo.GetOpsSheetsFeedBySlug(r.Context(), slug)
	if err != nil || f == nil {
		writeError(w, http.StatusNotFound, "sheets feed not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":             f.Name,
		"slug":             f.Slug,
		"theme_preset":     f.ThemePreset,
		"pagination_sec":   f.PaginationSec,
		"custom_css":       f.CustomCSS,
		"rows":             f.CachedRows,
		"payload_sha256":   f.PayloadSHA256,
		"last_synced_at":   f.LastSyncedAt,
		"hide_out_of_stock": f.HideOutOfStock,
	})
}

func (s *Server) handlePublicOpsSheetsPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	f, err := s.repo.GetOpsSheetsFeedBySlug(r.Context(), slug)
	if err != nil || f == nil {
		writeError(w, http.StatusNotFound, "sheets feed not found")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(f.Name)+`</title><style>body{margin:0;background:#0a0c10;color:#f8fafc;font-family:system-ui,sans-serif;padding:24px}table{width:100%;border-collapse:collapse}th,td{padding:12px 14px;border-bottom:1px solid #1e293b;text-align:left}th{color:#94a3b8;font-size:12px;text-transform:uppercase}</style></head><body><h1>`+html.EscapeString(f.Name)+`</h1><div id="tbl"></div><script>(function(){var key='ws_sheet_'+`+strconv.Quote(f.Slug)+`;function draw(d){if(!d||!d.rows||!d.rows.length){document.getElementById('tbl').textContent='No rows';return;}var cols=Object.keys(d.rows[0]).filter(function(k){return k[0]!=='_';});var h='<table><thead><tr>'+cols.map(function(c){return'<th>'+c+'</th>';}).join('')+'</tr></thead><tbody>';h+=d.rows.map(function(r){var bg=r._highlight_color?' style="background:'+r._highlight_color+'"':'';return'<tr'+bg+'>'+cols.map(function(c){return'<td>'+(r[c]??'')+'</td>';}).join('')+'</tr>';}).join('')+'</tbody></table>';document.getElementById('tbl').innerHTML=h;}function load(){fetch('/api/v1/public/ops/sheets/'+encodeURIComponent(`+strconv.Quote(f.Slug)+`)+'/data').then(function(r){return r.json();}).then(function(d){try{localStorage.setItem(key,JSON.stringify(d));}catch(e){}draw(d);}).catch(function(){try{draw(JSON.parse(localStorage.getItem(key)||'{}'));}catch(e){}});}load();setInterval(load,60000);})();</script></body></html>`)
}
