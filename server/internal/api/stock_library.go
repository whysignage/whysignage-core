package api

import (
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"github.com/whysignage/whysignage-core/server/internal/stock"
	"net/http"
)

func (s *Server) registerStockLibrary(mux *http.ServeMux) {
	library := stock.New()
	handle := s.requirePermission(rbac.PermMediaWrite, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		claims, ok := r.Context().Value(ctxUserClaims).(*UserClaims)
		if !ok || claims == nil || claims.UserID == "" || claims.WorkspaceID == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		library.Serve(w, r, claims.WorkspaceID+"\x00"+claims.UserID)
	})
	for _, path := range []string{"GET /api/v1/media/stock/providers", "POST /api/v1/media/stock/search", "POST /api/v1/media/stock/file"} {
		mux.HandleFunc(path, handle)
	}
}
