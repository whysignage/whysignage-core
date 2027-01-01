package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler serves the embedded React dashboard SPA with index.html fallback.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "embedded webui missing", http.StatusInternalServerError)
		})
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if _, err := fs.Stat(sub, clean); err == nil {
			if strings.HasPrefix(clean, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if clean == "index.html" ||
				clean == "favicon.ico" ||
				strings.HasPrefix(clean, "favicon-") ||
				clean == "apple-touch-icon.png" ||
				strings.HasPrefix(clean, "brand/") {
				w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			}
			if strings.HasSuffix(clean, ".ico") {
				w.Header().Set("Content-Type", "image/x-icon")
			} else if strings.HasSuffix(clean, ".svg") {
				w.Header().Set("Content-Type", "image/svg+xml")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if clean == "showroom.html" {
			http.NotFound(w, r)
			return
		}
		// SPA fallback to index.html if built
		if _, err := fs.Stat(sub, "index.html"); err == nil {
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html><body style="font-family:sans-serif;background:#0f172a;color:#e2e8f0;padding:2rem;"><h1>WhySignage Server</h1><p>API ready. Build the web dashboard with <code>cd web &amp;&amp; npm run build</code>.</p></body></html>`))
	})
}
