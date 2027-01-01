package api

import (
	"encoding/json"
	"fmt"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/rbac"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) paymentBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, private")
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		writeError(w, 401, "authentication required")
		return
	}
	ctx := r.Context()
	claims := ctx.Value(ctxUserClaims).(*UserClaims)
	perms := s.resolveUserPermissions(ctx, claims)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 0 || page > 10000 {
		writeError(w, 400, "invalid page")
		return
	}
	list, err := s.repo.PaymentRows(ctx, claims.WorkspaceID, page*50)
	if err != nil {
		writeError(w, 500, "payments unavailable")
		return
	}
	type row struct {
		db.PaymentRow
		Received, Tip, Refunded, Open int
		Invoice, Demo                 bool
		Document                      string
	}
	out := []row{}
	for _, order := range list {
		if len(out) == 50 {
			break
		}
		x := row{PaymentRow: order}
		if order.Raw != "" {
			var b bill
			if json.Unmarshal([]byte(order.Raw), &b) != nil {
				writeError(w, 500, "invalid payment record")
				return
			}
			x.Currency = b.Config.Currency
			x.Invoice = b.Invoice
			x.Demo = b.Config.Mode == "demo"
			x.Document = b.Document
			x.Received, x.Refunded = b.totals()
			for _, p := range b.Charges {
				if p.Status == "paid" {
					x.Tip += p.Tip
				} else if p.Status == "pending" {
					x.Open += p.Base
				}
			}
		} else if x.Payment == "paid" {
			x.Received = x.Total
		}
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"rows": out, "more": len(list) > 50,
		"operate": rbac.HasPermission(perms, rbac.PermPaymentsOperate) || rbac.HasPermission(perms, rbac.PermWorkspaceManage),
		"refund":  rbac.HasPermission(perms, rbac.PermPaymentsRefund) || rbac.HasPermission(perms, rbac.PermWorkspaceManage)})
}

func (s *Server) confirmRefund(w http.ResponseWriter, r *http.Request, o *db.MenuOrder, b *bill, q checkoutRequest) bool {
	ctx := r.Context()
	claims := ctx.Value(ctxUserClaims).(*UserClaims)
	perms := s.resolveUserPermissions(ctx, claims)
	if !rbac.HasPermission(perms, rbac.PermPaymentsRefund) && !rbac.HasPermission(perms, rbac.PermWorkspaceManage) {
		writeError(w, 403, "refund permission required")
		return false
	}
	if b.Config.Mode == "demo" {
		return true
	}
	valid := false
	for _, c := range b.Charges {
		if c.ID == q.ID && c.Status == "paid" && q.AlreadyRefunded == c.Refunded && q.Amount > 0 && q.Amount <= c.Base+c.Tip-c.Refunded {
			valid = true
		}
	}
	if !valid {
		writeError(w, 409, "invalid refund")
		return false
	}
	u, e := s.repo.GetUserByID(ctx, claims.UserID)
	if e != nil || u.WorkspaceID != o.WorkspaceID {
		writeError(w, 403, "account unavailable")
		return false
	}
	purpose := fmt.Sprintf("refund|%s|%s|%d.%02d %s|%s|%d", o.OrderCode, o.ID, q.Amount/100, q.Amount%100, b.Config.Currency, q.ID, q.AlreadyRefunded)
	if q.Action == "authorize-refund" {
		if _, e = s.issueAndSendEmailOTP(ctx, r, u, purpose, true); e != nil {
			writeError(w, 429, "OTP unavailable. Check SMTP or wait before retrying.")
			return false
		}
		writeJSON(w, 200, map[string]bool{"sent": true})
		return false
	}
	if s.verifyActiveOTP(ctx, u, purpose, q.Code) != nil {
		writeError(w, 403, "invalid or expired verification code")
		return false
	}
	return true
}

func (s *Server) checkoutAudit(r *http.Request, action, target string, amount int) {
	c := r.Context().Value(ctxUserClaims).(*UserClaims)
	_ = s.repo.AddAuditLog(r.Context(), &db.AuditLog{WorkspaceID: c.WorkspaceID, ActorID: c.UserID, Action: "MENU_CHECKOUT_" + strings.ToUpper(action), TargetType: "menu", TargetID: target, Severity: "info", DetailsJSON: fmt.Sprintf(`{"amount_cents":%d}`, amount)})
}
