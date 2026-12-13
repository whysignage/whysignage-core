package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
)

// Pure-Go 5x7 uppercase/ASCII bitmap glyph map for deterministic CGO_ENABLED=0 Visual Dry-Run PNG rendering.
var dryRunFont5x7 = map[rune][7]uint8{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0E},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x07, 0x02, 0x02, 0x02, 0x12, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x0E, 0x10, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x01, 0x0E},
	':': {0x00, 0x04, 0x04, 0x00, 0x04, 0x04, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'_': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1F},
	'!': {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'%': {0x19, 0x1A, 0x02, 0x04, 0x08, 0x0B, 0x13},
	'$': {0x04, 0x0F, 0x14, 0x0E, 0x05, 0x1E, 0x04},
	'(': {0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02},
	')': {0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08},
	'|': {0x04, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'#': {0x0A, 0x1F, 0x0A, 0x0A, 0x1F, 0x0A, 0x00},
	',': {0x00, 0x00, 0x00, 0x00, 0x04, 0x04, 0x08},
}

func drawBitmapText(img *image.RGBA, x, y, scale int, col color.RGBA, text string, maxWidth int) {
	if scale < 1 {
		scale = 1
	}
	upper := strings.ToUpper(text)
	cx := x
	step := 6 * scale
	for _, r := range upper {
		if maxWidth > 0 && cx+step > x+maxWidth {
			break
		}
		glyph, ok := dryRunFont5x7[r]
		if !ok {
			glyph = dryRunFont5x7[' ']
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for bit := 0; bit < 5; bit++ {
				if (bits>>(4-bit))&1 == 1 {
					rx := cx + bit*scale
					ry := y + row*scale
					for dy := 0; dy < scale; dy++ {
						for dx := 0; dx < scale; dx++ {
							if image.Pt(rx+dx, ry+dy).In(img.Bounds()) {
								img.SetRGBA(rx+dx, ry+dy, col)
							}
						}
					}
				}
			}
		}
		cx += step
	}
}

func fillRect(img *image.RGBA, r image.Rectangle, col color.RGBA) {
	clipped := r.Intersect(img.Bounds())
	if clipped.Empty() {
		return
	}
	draw.Draw(img, clipped, &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func strokeRect(img *image.RGBA, r image.Rectangle, thickness int, col color.RGBA) {
	if thickness < 1 {
		thickness = 1
	}
	fillRect(img, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+thickness), col)
	fillRect(img, image.Rect(r.Min.X, r.Max.Y-thickness, r.Max.X, r.Max.Y), col)
	fillRect(img, image.Rect(r.Min.X, r.Min.Y, r.Min.X+thickness, r.Max.Y), col)
	fillRect(img, image.Rect(r.Max.X-thickness, r.Min.Y, r.Max.X, r.Max.Y), col)
}

func parseHexColorRGBA(hexStr string, fallback color.RGBA) color.RGBA {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return color.RGBA{R: uint8((v >> 16) & 0xFF), G: uint8((v >> 8) & 0xFF), B: uint8(v & 0xFF), A: 255}
}

func parseResolutionWH(res string) (int, int) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(res)), "x")
	if len(parts) != 2 {
		return 1920, 1080
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w < 100 || h < 100 || w > 15360 || h > 15360 {
		return 1920, 1080
	}
	return w, h
}

func (s *Server) resolveDeviceScreenGeometry(ctx context.Context, dev *db.Device) (targetW, targetH int, orientation string) {
	targetW, targetH = 1920, 1080
	orientation = "landscape"
	if dev == nil {
		return targetW, targetH, orientation
	}
	if dev.Resolution != "" {
		targetW, targetH = parseResolutionWH(dev.Resolution)
	}
	rotatedPortrait := false
	if cfg, err := s.repo.GetDeviceConfig(ctx, dev.ID); err == nil && cfg != nil {
		if cfg.Resolution != "" {
			targetW, targetH = parseResolutionWH(cfg.Resolution)
		}
		if cfg.RotationDegrees == 90 || cfg.RotationDegrees == 270 {
			rotatedPortrait = true
		}
	}
	if outputs, err := s.repo.ListDisplayOutputs(ctx, dev.ID); err == nil && len(outputs) > 0 {
		if strings.HasPrefix(strings.ToLower(outputs[0].Orientation), "portrait") {
			rotatedPortrait = true
		}
	}
	if rotatedPortrait && targetW > targetH {
		targetW, targetH = targetH, targetW
	}
	if targetH > targetW {
		orientation = "portrait"
	} else {
		orientation = "landscape"
	}
	return targetW, targetH, orientation
}

type visualDryRunRequest struct {
	WorkspaceID  string
	AgentName    string
	DraftID      string
	Title        string
	IntentReason string
	TargetDevice *db.Device
	Template     *db.Template
	Slide        *declarativeSlideInput
	PluginID     string
	PluginMode   string
	Diffs        []operationDiff
}

type visualDryRunResult struct {
	PNGBytes    []byte
	SHA256      string
	TargetW     int
	TargetH     int
	CanvasW     int
	CanvasH     int
	Orientation string
}

// renderVisualDryRunPNG renders a deterministic sandbox PNG preview matching the target display resolution & orientation,
// stores it in CAS, and returns its metadata for HITL approval notifications & dashboard cards.
func (s *Server) renderVisualDryRunPNG(ctx context.Context, req visualDryRunRequest) (*visualDryRunResult, error) {
	targetW, targetH, orientation := s.resolveDeviceScreenGeometry(ctx, req.TargetDevice)
	if req.TargetDevice == nil && req.Template != nil && req.Template.Width >= 100 && req.Template.Height >= 100 {
		targetW, targetH = req.Template.Width, req.Template.Height
		if targetH > targetW {
			orientation = "portrait"
		} else {
			orientation = "landscape"
		}
	}

	// Scale canvas proportionally so preview stays crisp and lightweight while preserving exact orientation & aspect ratio.
	maxDim := 960
	canvasW, canvasH := targetW, targetH
	if canvasW >= canvasH && canvasW > maxDim {
		canvasH = (canvasH * maxDim) / canvasW
		canvasW = maxDim
	} else if canvasH > canvasW && canvasH > maxDim {
		canvasW = (canvasW * maxDim) / canvasH
		canvasH = maxDim
	}
	if canvasW < 320 {
		canvasW = 320
	}
	if canvasH < 240 {
		canvasH = 240
	}

	img := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	bg := color.RGBA{R: 11, G: 18, B: 32, A: 255}
	panel := color.RGBA{R: 22, G: 33, B: 56, A: 255}
	border := color.RGBA{R: 56, G: 189, B: 248, A: 255}
	accent := color.RGBA{R: 37, G: 99, B: 235, A: 255}
	if req.Slide != nil && req.Slide.AccentColor != "" {
		accent = parseHexColorRGBA(req.Slide.AccentColor, accent)
	}
	white := color.RGBA{R: 248, G: 250, B: 252, A: 255}
	muted := color.RGBA{R: 148, G: 163, B: 184, A: 255}
	amber := color.RGBA{R: 245, G: 158, B: 11, A: 255}

	fillRect(img, img.Bounds(), bg)

	// Top sandbox watermark bar
	headerH := 42
	fillRect(img, image.Rect(0, 0, canvasW, headerH), color.RGBA{R: 15, G: 23, B: 42, A: 255})
	fillRect(img, image.Rect(0, headerH-2, canvasW, headerH), accent)
	headerLine := fmt.Sprintf("VISUAL DRY-RUN | %dx%d %s | %s", targetW, targetH, strings.ToUpper(orientation), req.DraftID)
	drawBitmapText(img, 14, 14, 2, amber, headerLine, canvasW-28)

	stageTop := headerH + 12
	stageBottom := canvasH - 46
	stageRect := image.Rect(16, stageTop, canvasW-16, stageBottom)
	fillRect(img, stageRect, panel)
	strokeRect(img, stageRect, 2, border)

	stageW := stageRect.Dx()
	stageH := stageRect.Dy()

	// Draw template zones if present
	if req.Template != nil && len(req.Template.Zones) > 0 {
		for _, z := range req.Template.Zones {
			zx0 := stageRect.Min.X + int(z.X*float64(stageW))
			zy0 := stageRect.Min.Y + int(z.Y*float64(stageH))
			zx1 := zx0 + int(z.W*float64(stageW))
			zy1 := zy0 + int(z.H*float64(stageH))
			zRect := image.Rect(zx0, zy0, zx1, zy1).Inset(4)
			fillRect(img, zRect, color.RGBA{R: 30, G: 41, B: 59, A: 255})
			strokeRect(img, zRect, 2, accent)
			label := z.Name
			if label == "" {
				label = z.ID
			}
			drawBitmapText(img, zRect.Min.X+10, zRect.Min.Y+10, 2, white, "ZONE: "+label, zRect.Dx()-20)
		}
	}

	// Render declarative slide preview or plugin/diff summary inside stage
	contentRect := stageRect.Inset(24)
	if req.Slide != nil {
		fillRect(img, image.Rect(contentRect.Min.X, contentRect.Min.Y, contentRect.Max.X, contentRect.Min.Y+10), accent)
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+24, 2, muted, "PRESET: "+req.Slide.TemplatePreset, contentRect.Dx()-16)
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+54, 3, white, req.Slide.Headline, contentRect.Dx()-16)
		if req.Slide.Subheadline != "" {
			drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+94, 2, border, req.Slide.Subheadline, contentRect.Dx()-16)
		}
		if req.Slide.Body != "" {
			drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+128, 2, muted, req.Slide.Body, contentRect.Dx()-16)
		}
		if req.Slide.PriceBadge != "" {
			badgeRect := image.Rect(contentRect.Min.X+8, contentRect.Max.Y-56, contentRect.Min.X+220, contentRect.Max.Y-12)
			fillRect(img, badgeRect, accent)
			drawBitmapText(img, badgeRect.Min.X+12, badgeRect.Min.Y+14, 3, white, req.Slide.PriceBadge, badgeRect.Dx()-24)
		}
	} else if req.PluginID != "" {
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+20, 3, white, "PLUGIN: "+req.PluginID, contentRect.Dx()-16)
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+60, 2, border, "MODE: "+req.PluginMode, contentRect.Dx()-16)
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+96, 2, muted, req.Title, contentRect.Dx()-16)
	} else {
		drawBitmapText(img, contentRect.Min.X+8, contentRect.Min.Y+20, 3, white, req.Title, contentRect.Dx()-16)
		yOff := contentRect.Min.Y + 62
		for i, d := range req.Diffs {
			if i >= 5 || yOff > contentRect.Max.Y-24 {
				break
			}
			drawBitmapText(img, contentRect.Min.X+8, yOff, 2, muted, fmt.Sprintf("%s: %s", d.Action, d.Summary), contentRect.Dx()-16)
			yOff += 24
		}
	}

	// Bottom audit intent footer
	footerY := canvasH - 36
	fillRect(img, image.Rect(0, footerY, canvasW, canvasH), color.RGBA{R: 15, G: 23, B: 42, A: 255})
	footer := fmt.Sprintf("AGENT: %s | INTENT: %s", req.AgentName, req.IntentReason)
	drawBitmapText(img, 14, footerY+11, 2, muted, footer, canvasW-28)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	pngBytes := buf.Bytes()
	sum := sha256.Sum256(pngBytes)
	shaHex := hex.EncodeToString(sum[:])

	if s.cas != nil {
		if meta, putErr := s.cas.Put(ctx, bytes.NewReader(pngBytes)); putErr == nil && meta.SHA256 != "" {
			shaHex = meta.SHA256
		}
	}

	return &visualDryRunResult{
		PNGBytes:    pngBytes,
		SHA256:      shaHex,
		TargetW:     targetW,
		TargetH:     targetH,
		CanvasW:     canvasW,
		CanvasH:     canvasH,
		Orientation: orientation,
	}, nil
}

// handleAgentDraftPreviewPNG serves the sandboxed Visual Dry-Run PNG for a draft to authenticated dashboard users or the owning agent.
func (s *Server) handleAgentDraftPreviewPNG(w http.ResponseWriter, r *http.Request) {
	draftID := strings.TrimSpace(r.PathValue("draft_id"))
	if draftID == "" {
		writeError(w, http.StatusBadRequest, "draft_id required")
		return
	}

	var wsID string
	if _, isAgent := isAgentCredentialRequest(r); isAgent {
		agent, authErr := s.authenticateAgentRequest(r, nil)
		if authErr != nil {
			s.writeAgentAuthFailure(w, r, authErr)
			return
		}
		wsID = agent.WorkspaceID
	} else {
		claims, statusCode, errMsg := s.authenticateBrowserRead(r)
		if claims == nil {
			if statusCode == 0 {
				statusCode = http.StatusUnauthorized
			}
			writeError(w, statusCode, errMsg)
			return
		}
		perms := s.resolveUserPermissions(r.Context(), claims)
		if !rbac.HasPermission(perms, rbac.PermAgentsManage) &&
			!rbac.HasPermission(perms, rbac.PermApprovalsReview) &&
			!rbac.HasPermission(perms, rbac.PermTemplatesRead) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		wsID = claims.WorkspaceID
	}

	cs, err := s.repo.GetAgentChangeSetByDraftID(r.Context(), wsID, draftID)
	if err != nil || cs == nil || cs.PreviewPNGSHA256 == "" {
		writeError(w, http.StatusNotFound, "draft preview not found")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	s.serveCASPNG(w, r, cs.PreviewPNGSHA256)
}

// handleQuickApprovalPreviewPNG serves the Visual Dry-Run PNG inside 1-click approval links using the signed quick approval token.
func (s *Server) handleQuickApprovalPreviewPNG(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	wsID, ok := s.verifyQuickApprovalToken(token, id)
	if !ok {
		http.Error(w, "invalid or expired approval token", http.StatusUnauthorized)
		return
	}
	ar, err := s.repo.GetApprovalRequest(r.Context(), id)
	if err != nil || ar.WorkspaceID != wsID {
		http.NotFound(w, r)
		return
	}
	cs, csErr := s.repo.GetAgentChangeSet(r.Context(), ar.ResourceID)
	if csErr != nil || cs == nil || cs.PreviewPNGSHA256 == "" {
		http.NotFound(w, r)
		return
	}
	s.serveCASPNG(w, r, cs.PreviewPNGSHA256)
}

func (s *Server) serveCASPNG(w http.ResponseWriter, r *http.Request, shaHex string) {
	if s.cas == nil {
		writeError(w, http.StatusNotFound, "storage unavailable")
		return
	}
	rc, _, err := s.cas.Open(r.Context(), shaHex)
	if err != nil {
		writeError(w, http.StatusNotFound, "preview image not found")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "image/png")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}
