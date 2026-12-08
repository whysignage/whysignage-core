package db

import (
	"context"
	"os"
	"strings"
	"testing"
)

func openTestQueueDB(t *testing.T) (*Repository, string) {
	t.Helper()
	ctx := context.Background()
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		dsn = "sqlite://:memory:"
	}
	database, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open db failed: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	repo := NewRepository(database)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultWorkspace failed: %v", err)
	}
	if dsn != "sqlite://:memory:" {
		_, _ = database.Exec(ctx, `DELETE FROM queue_locations WHERE workspace_id = ?`, ws.ID)
	}
	return repo, ws.ID
}

func TestV232QueueRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	repo, wsID := openTestQueueDB(t)

	loc := &QueueLocation{
		WorkspaceID:    wsID,
		Slug:           "flagship-milano",
		Name:           "Flagship Milano",
		Timezone:       "Europe/Rome",
		DefaultLocale:  "it",
		Status:         "open",
		MaxWaiting:     20,
		AvgServiceSec:  180,
		EnableSound:    true,
		AutoResetDaily: true,
	}
	if err := repo.CreateQueueLocation(ctx, loc, false); err != nil {
		t.Fatalf("CreateQueueLocation: %v", err)
	}

	svcStd := &QueueService{
		LocationID: loc.ID, WorkspaceID: wsID, Code: "A", Name: "Cassa",
		Color: "#2563eb", PriorityWeight: 0, EstimatedServiceSec: 180, Active: true, SortOrder: 1,
	}
	svcVip := &QueueService{
		LocationID: loc.ID, WorkspaceID: wsID, Code: "V", Name: "Ritiro Express",
		Color: "#10b981", PriorityWeight: 50, EstimatedServiceSec: 120, Active: true, SortOrder: 2,
	}
	if err := repo.CreateQueueService(ctx, svcStd); err != nil {
		t.Fatalf("CreateQueueService std: %v", err)
	}
	if err := repo.CreateQueueService(ctx, svcVip); err != nil {
		t.Fatalf("CreateQueueService vip: %v", err)
	}

	cnt := &QueueCounter{
		LocationID: loc.ID, WorkspaceID: wsID, Code: "1", Name: "Box 1", Status: "open",
	}
	if err := repo.CreateQueueCounter(ctx, cnt); err != nil {
		t.Fatalf("CreateQueueCounter: %v", err)
	}

	t1, err := repo.IssueQueueTicket(ctx, IssueQueueTicketInput{LocationID: loc.ID, ServiceID: svcStd.ID, CustomerName: "Mario"})
	if err != nil {
		t.Fatalf("Issue t1: %v", err)
	}
	if t1.Ticket.TicketCode != "A001" || t1.PositionAhead != 0 {
		t.Fatalf("unexpected t1: %+v", t1.Ticket)
	}

	t2, err := repo.IssueQueueTicket(ctx, IssueQueueTicketInput{LocationID: loc.ID, ServiceID: svcVip.ID, CustomerName: "Lucia"})
	if err != nil {
		t.Fatalf("Issue t2: %v", err)
	}
	if t2.Ticket.TicketCode != "V001" || t2.PositionAhead != 0 {
		t.Fatalf("expected VIP ticket ahead=0 due to priority_weight=50, got %+v", t2)
	}

	called, err := repo.CallNextQueueTicket(ctx, wsID, cnt.ID, "", "op-1")
	if err != nil {
		t.Fatalf("CallNext: %v", err)
	}
	if called.ID != t2.Ticket.ID || called.Status != "called" {
		t.Fatalf("expected VIP V001 to be called first, got %+v", called)
	}

	recalled, err := repo.RecallQueueTicket(ctx, wsID, called.ID)
	if err != nil || recalled.RecallCount != 1 {
		t.Fatalf("Recall: %v %+v", err, recalled)
	}
	serving, err := repo.StartServingQueueTicket(ctx, wsID, called.ID)
	if err != nil || serving.Status != "serving" {
		t.Fatalf("StartServing: %v %+v", err, serving)
	}

	// Calling next while serving auto-completes previous ticket and calls A001.
	called2, err := repo.CallNextQueueTicket(ctx, wsID, cnt.ID, "", "op-1")
	if err != nil || called2.ID != t1.Ticket.ID {
		t.Fatalf("CallNext 2: %v %+v", err, called2)
	}
	prev, err := repo.GetQueueTicket(ctx, wsID, called.ID)
	if err != nil || prev.Status != "completed" {
		t.Fatalf("expected previous ticket completed, got %+v (err=%v)", prev, err)
	}

	// Transfer A001 to VIP service -> back to waiting, counter cleared.
	transferred, err := repo.TransferQueueTicket(ctx, wsID, called2.ID, svcVip.ID, 10)
	if err != nil || transferred.Status != "waiting" || transferred.ServiceID != svcVip.ID {
		t.Fatalf("TransferQueueTicket: %v %+v", err, transferred)
	}

	// Cancel by public token.
	cancelled, err := repo.CancelQueueTicketByToken(ctx, transferred.PublicToken)
	if err != nil || cancelled.Status != "cancelled" {
		t.Fatalf("CancelQueueTicketByToken: %v %+v", err, cancelled)
	}

	analytics, err := repo.GetQueueAnalytics(ctx, wsID, loc.ID, "", "")
	if err != nil {
		t.Fatalf("GetQueueAnalytics: %v", err)
	}
	if analytics.TotalIssued != 2 || analytics.ServedCount != 1 || analytics.CancelledCount != 1 {
		t.Fatalf("unexpected analytics: %+v", analytics)
	}

	if err := repo.ResetQueueLocation(ctx, wsID, loc.ID); err != nil {
		t.Fatalf("ResetQueueLocation: %v", err)
	}
	t3, err := repo.IssueQueueTicket(ctx, IssueQueueTicketInput{LocationID: loc.ID, ServiceID: svcStd.ID})
	if err != nil || t3.Ticket.TicketCode != "A001" {
		t.Fatalf("expected reset seq A001, got %+v (err=%v)", t3, err)
	}
}
