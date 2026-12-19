package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

func buildTestZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := fw.Write(body); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func uploadMediaWithCustomPartCT(t *testing.T, h http.Handler, token, filename, partCT string, payload []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	if partCT != "" {
		hdr.Set("Content-Type", partCT)
	}
	fw, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMediaMagicBytesAllowsValidFormatsAndNormalizesMime(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	pptxBytes := buildTestZipBytes(t, map[string][]byte{
		"[Content_Types].xml": []byte(`<Types/>`),
		"ppt/presentation.xml": []byte(`<p:presentation/>`),
	})
	docxBytes := buildTestZipBytes(t, map[string][]byte{
		"[Content_Types].xml": []byte(`<Types/>`),
		"word/document.xml":   []byte(`<w:document/>`),
	})
	xlsxBytes := buildTestZipBytes(t, map[string][]byte{
		"[Content_Types].xml": []byte(`<Types/>`),
		"xl/workbook.xml":     []byte(`<workbook/>`),
	})
	odpBytes := buildTestZipBytes(t, map[string][]byte{
		"mimetype":    []byte("application/vnd.oasis.opendocument.presentation"),
		"content.xml": []byte(`<office:document-content/>`),
	})

	cases := []struct {
		name     string
		filename string
		partCT   string
		payload  []byte
		wantMime string
	}{
		{
			name:     "png with spoofed text/html part header normalized to image/png",
			filename: "banner.png",
			partCT:   "text/html",
			payload:  []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
			wantMime: "image/png",
		},
		{
			name:     "jpeg",
			filename: "photo.jpg",
			payload:  []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'},
			wantMime: "image/jpeg",
		},
		{
			name:     "gif87a",
			filename: "anim87.gif",
			payload:  []byte("GIF87a\x01\x00\x01\x00\x00"),
			wantMime: "image/gif",
		},
		{
			name:     "gif89a",
			filename: "anim89.gif",
			payload:  []byte("GIF89a\x01\x00\x01\x00\x00"),
			wantMime: "image/gif",
		},
		{
			name:     "webp",
			filename: "hero.webp",
			payload:  []byte("RIFF\x24\x00\x00\x00WEBPVP8 "),
			wantMime: "image/webp",
		},
		{
			name:     "bmp",
			filename: "bitmap.bmp",
			payload:  []byte{'B', 'M', 0x36, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x36, 0x00, 0x00, 0x00},
			wantMime: "image/bmp",
		},
		{
			name:     "avif",
			filename: "modern.avif",
			payload:  []byte("\x00\x00\x00\x18ftypavif\x00\x00\x00\x00avifmif1"),
			wantMime: "image/avif",
		},
		{
			name:     "safe svg",
			filename: "icon.svg",
			payload:  []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg>`),
			wantMime: "image/svg+xml",
		},
		{
			name:     "mp4 ftyp",
			filename: "spot.mp4",
			payload:  []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42"),
			wantMime: "video/mp4",
		},
		{
			name:     "mp4 moov-first",
			filename: "legacy.mp4",
			payload:  buildSyntheticMP4(12000, 1000),
			wantMime: "video/mp4",
		},
		{
			name:     "mov quicktime",
			filename: "clip.mov",
			payload:  []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  "),
			wantMime: "video/quicktime",
		},
		{
			name:     "webm ebml",
			filename: "loop.webm",
			payload:  []byte("\x1a\x45\xdf\xa3\x9f\x42\x82\x84webm"),
			wantMime: "video/webm",
		},
		{
			name:     "mkv ebml",
			filename: "loop.mkv",
			payload:  []byte("\x1a\x45\xdf\xa3\x9f\x42\x82\x88matroska"),
			wantMime: "video/x-matroska",
		},
		{
			name:     "wav",
			filename: "spot.wav",
			payload:  makeTinyWAV(1600),
			wantMime: "audio/wav",
		},
		{
			name:     "mp3 id3",
			filename: "track.mp3",
			payload:  []byte{'I', 'D', '3', 0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xFF, 0xFB, 0x90, 0x00},
			wantMime: "audio/mpeg",
		},
		{
			name:     "mp3 raw frame sync",
			filename: "raw.mp3",
			payload:  []byte{0xFF, 0xFB, 0x90, 0x64, 0x00, 0x00},
			wantMime: "audio/mpeg",
		},
		{
			name:     "aac adts",
			filename: "jingle.aac",
			payload:  []byte{0xFF, 0xF1, 0x50, 0x80, 0x02, 0x1F, 0xFC},
			wantMime: "audio/aac",
		},
		{
			name:     "ogg",
			filename: "ambient.ogg",
			payload:  []byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00"),
			wantMime: "audio/ogg",
		},
		{
			name:     "opus",
			filename: "voice.opus",
			payload:  append([]byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01\x13"), []byte("OpusHead\x01\x02")...),
			wantMime: "audio/opus",
		},
		{
			name:     "flac",
			filename: "hifi.flac",
			payload:  []byte("fLaC\x00\x00\x00\x22"),
			wantMime: "audio/flac",
		},
		{
			name:     "m4a",
			filename: "podcast.m4a",
			payload:  []byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00M4A mp42"),
			wantMime: "audio/mp4",
		},
		{
			name:     "pdf",
			filename: "brochure.pdf",
			payload:  []byte("%PDF-1.7\n%%EOF\n"),
			wantMime: "application/pdf",
		},
		{
			name:     "pptx",
			filename: "deck.pptx",
			payload:  pptxBytes,
			wantMime: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		},
		{
			name:     "docx",
			filename: "menu.docx",
			payload:  docxBytes,
			wantMime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		},
		{
			name:     "xlsx",
			filename: "prices.xlsx",
			payload:  xlsxBytes,
			wantMime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		},
		{
			name:     "odp",
			filename: "slides.odp",
			payload:  odpBytes,
			wantMime: "application/vnd.oasis.opendocument.presentation",
		},
		{
			name:     "legacy ppt ole2",
			filename: "legacy.ppt",
			payload:  []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0x00, 0x00},
			wantMime: "application/vnd.ms-powerpoint",
		},
		{
			name:     "legacy doc ole2",
			filename: "legacy.doc",
			payload:  []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0x00, 0x00},
			wantMime: "application/msword",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := uploadMediaWithCustomPartCT(t, h, token, tc.filename, tc.partCT, tc.payload)
			if rec.Code != http.StatusCreated {
				t.Fatalf("expected 201 for %s, got %d: %s", tc.filename, rec.Code, rec.Body.String())
			}
			var asset db.MediaAsset
			if err := json.Unmarshal(rec.Body.Bytes(), &asset); err != nil {
				t.Fatalf("unmarshal asset: %v", err)
			}
			if asset.MimeType != tc.wantMime {
				t.Fatalf("expected canonical mime %q, got %q", tc.wantMime, asset.MimeType)
			}
		})
	}
}

func TestMediaMagicBytesBlocksSpoofedMaliciousUploadsAndWritesNoCAS(t *testing.T) {
	h, repo, wsModel := newTestServer(t)
	token := setupAdminToken(t, h)

	plainZip := buildTestZipBytes(t, map[string][]byte{
		"readme.txt": []byte("not a presentation"),
	})

	cases := []struct {
		name     string
		filename string
		partCT   string
		payload  []byte
	}{
		{
			name:     "html disguised as png with forged image/png header",
			filename: "banner.png",
			partCT:   "image/png",
			payload:  []byte("<!DOCTYPE html><html><script>alert(1)</script></html>"),
		},
		{
			name:     "html disguised as gif",
			filename: "promo.gif",
			partCT:   "image/gif",
			payload:  []byte("<html><body>spoof</body></html>"),
		},
		{
			name:     "html disguised as jpg",
			filename: "photo.jpg",
			partCT:   "image/jpeg",
			payload:  []byte("<script>alert(1)</script>"),
		},
		{
			name:     "html disguised as mp4",
			filename: "video.mp4",
			partCT:   "video/mp4",
			payload:  []byte("<html>not a video</html>"),
		},
		{
			name:     "html disguised as pdf",
			filename: "doc.pdf",
			partCT:   "application/pdf",
			payload:  []byte("<html>not a pdf</html>"),
		},
		{
			name:     "windows PE executable disguised as png",
			filename: "logo.png",
			partCT:   "image/png",
			payload:  []byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00\xff\xff"),
		},
		{
			name:     "ELF binary disguised as mp4",
			filename: "clip.mp4",
			partCT:   "video/mp4",
			payload:  []byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00"),
		},
		{
			name:     "cross-format png bytes named mp4",
			filename: "video.mp4",
			partCT:   "video/mp4",
			payload:  []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
		},
		{
			name:     "cross-format gif bytes named png",
			filename: "photo.png",
			partCT:   "image/png",
			payload:  []byte("GIF89a\x01\x00\x01\x00\x00"),
		},
		{
			name:     "cross-format avif bytes named mp4",
			filename: "clip.mp4",
			partCT:   "video/mp4",
			payload:  []byte("\x00\x00\x00\x18ftypavif\x00\x00\x00\x00avifmif1"),
		},
		{
			name:     "cross-format mkv bytes named webm",
			filename: "clip.webm",
			partCT:   "video/webm",
			payload:  []byte("\x1a\x45\xdf\xa3\x9f\x42\x82\x88matroska"),
		},
		{
			name:     "generic zip disguised as pptx",
			filename: "deck.pptx",
			partCT:   "application/vnd.openxmlformats-officedocument.presentationml.presentation",
			payload:  plainZip,
		},
		{
			name:     "double extension png.html",
			filename: "trick.png.html",
			partCT:   "image/png",
			payload:  []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
		},
		{
			name:     "disallowed exe extension",
			filename: "payload.exe",
			partCT:   "application/octet-stream",
			payload:  []byte("MZ\x90\x00\x03\x00\x00\x00"),
		},
		{
			name:     "missing extension",
			filename: "noext",
			partCT:   "image/png",
			payload:  []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
		},
		{
			name:     "svg with onload XSS handler",
			filename: "xss.svg",
			partCT:   "image/svg+xml",
			payload:  []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`),
		},
		{
			name:     "svg with script element",
			filename: "script.svg",
			partCT:   "image/svg+xml",
			payload:  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		},
		{
			name:     "svg with foreignObject",
			filename: "foreign.svg",
			partCT:   "image/svg+xml",
			payload:  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><body xmlns="http://www.w3.org/1999/xhtml"/></foreignObject></svg>`),
		},
		{
			name:     "svg with javascript URI",
			filename: "jsuri.svg",
			partCT:   "image/svg+xml",
			payload:  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><a href="javascript:alert(1)"><rect width="10" height="10"/></a></svg>`),
		},
		{
			name:     "svg with DOCTYPE ENTITY XXE",
			filename: "xxe.svg",
			partCT:   "image/svg+xml",
			payload:  []byte(`<!DOCTYPE svg [<!ENTITY xxe "boom">]><svg xmlns="http://www.w3.org/2000/svg">&xxe;</svg>`),
		},
		{
			name:     "empty file named png",
			filename: "empty.png",
			partCT:   "image/png",
			payload:  []byte{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := uploadMediaWithCustomPartCT(t, h, token, tc.filename, tc.partCT, tc.payload)
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("expected 415 for %s (%s), got %d: %s", tc.name, tc.filename, rec.Code, rec.Body.String())
			}
		})
	}

	assets, err := repo.ListMediaAssets(t.Context(), wsModel.ID)
	if err != nil {
		t.Fatalf("ListMediaAssets: %v", err)
	}
	if len(assets) != 0 {
		t.Fatalf("expected 0 stored media assets after rejected uploads, got %d", len(assets))
	}
}

func TestHTML5ZipRejectsPrependedPolyglotAndNonZipExtension(t *testing.T) {
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	validZip := buildTestZipBytes(t, map[string][]byte{
		"index.html": []byte("<html><body>Hello</body></html>"),
	})
	polyglot := append([]byte("<html><script>alert(1)</script></html>"), validZip...)

	sendZip := func(filename string, body []byte) *httptest.ResponseRecorder {
		var mp bytes.Buffer
		mw := multipart.NewWriter(&mp)
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write(body)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/media/html5-zip", &mp)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	polyRec := sendZip("polyglot.zip", polyglot)
	if polyRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for prepended HTML/ZIP polyglot, got %d: %s", polyRec.Code, polyRec.Body.String())
	}

	badExtRec := sendZip("bundle.html", validZip)
	if badExtRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for non-.zip filename on html5-zip, got %d: %s", badExtRec.Code, badExtRec.Body.String())
	}

	okRec := sendZip("bundle.zip", validZip)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid html5 zip, got %d: %s", okRec.Code, okRec.Body.String())
	}
}

func TestWebDAVSyncSkipsSpoofedMediaFiles(t *testing.T) {
	t.Setenv("WHYSIGNAGE_ALLOW_PRIVATE_URLS", "true")
	h, _, _ := newTestServer(t)
	token := setupAdminToken(t, h)

	spoofHTML := []byte("<!DOCTYPE html><script>alert(1)</script>")
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("kiosk:secret"))
	davSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == "PROPFIND" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/remote.php/dav/files/kiosk/spoof.png</d:href>
    <d:propstat><d:prop><d:getcontentlength>40</d:getcontentlength><d:getcontenttype>image/png</d:getcontenttype><d:getetag>"spoof1"</d:getetag></d:prop></d:propstat>
  </d:response>
</d:multistatus>`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/remote.php/dav/files/kiosk/spoof.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(spoofHTML)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer davSrv.Close()

	intRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations", token, map[string]any{
		"kind":     "nextcloud",
		"name":     "Spoof Test Folder",
		"base_url": davSrv.URL + "/remote.php/dav/files/kiosk/",
		"config":   map[string]any{"username": "kiosk", "password": "secret"},
	})
	if intRec.Code != http.StatusCreated {
		t.Fatalf("create integration failed: %d %s", intRec.Code, intRec.Body.String())
	}
	var nc db.IntegrationRecord
	_ = json.Unmarshal(intRec.Body.Bytes(), &nc)

	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/integrations/"+nc.ID+"/sync-media", token, nil)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync-media failed: %d %s", syncRec.Code, syncRec.Body.String())
	}
	var res struct {
		ImportedCount int      `json:"imported_count"`
		Errors        []string `json:"errors"`
	}
	_ = json.Unmarshal(syncRec.Body.Bytes(), &res)
	if res.ImportedCount != 0 || len(res.Errors) == 0 {
		t.Fatalf("expected spoofed WebDAV file to be rejected with 0 imports, got %+v", res)
	}

	mediaRec := doJSON(t, h, http.MethodGet, "/api/v1/media", token, nil)
	if strings.Contains(mediaRec.Body.String(), "spoof.png") {
		t.Fatalf("spoofed WebDAV file should not exist in /api/v1/media: %s", mediaRec.Body.String())
	}
}
