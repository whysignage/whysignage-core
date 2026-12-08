package db

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestV239TrainFIDSRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	b := &TrainBoard{
		WorkspaceID:  ws.ID,
		Name:         "Milano Centrale Lobby",
		Slug:         "hotel-centrale",
		StationCode:  "Milano Centrale",
		StationName:  "Milano Centrale",
		Country:      "IT",
		OperatorName: "FS / SBB EC",
		Timezone:     "Europe/Rome",
		Direction:    "both",
		Provider:     "swiss_opendata",
		DisplayStyle: "splitflap",
		Theme:        "solari-classic",
	}
	if err := repo.CreateTrainBoard(ctx, b); err != nil {
		t.Fatalf("CreateTrainBoard: %v", err)
	}

	snap := &TrainSnapshot{
		Provider:      "swiss_opendata",
		Attribution:   "opentransportdata.swiss",
		FetchedAt:     time.Now().UTC().Format(time.RFC3339),
		PayloadSHA256: "abc123sha",
		Departures: []TrainDepartureRow{
			{
				ID:            "t1",
				Direction:     "departures",
				TrainNumber:   "EC 158",
				TrainCategory: "EC",
				Destination:   "Zürich HB",
				ScheduledTime: "14:10",
				EstimatedTime: "14:10",
				Platform:      "4",
				Status:        "ON TIME",
				Active:        true,
			},
		},
	}
	if err := repo.UpdateTrainBoardCache(ctx, b.ID, snap, ""); err != nil {
		t.Fatalf("UpdateTrainBoardCache: %v", err)
	}

	got, err := repo.GetTrainBoardBySlug(ctx, "hotel-centrale")
	if err != nil || got.CachedSnapshot == nil || got.PayloadSHA256 != "abc123sha" {
		t.Fatalf("unexpected train board fetch: %+v err=%v", got, err)
	}

	entry := &TrainDepartureRow{
		BoardID:       b.ID,
		Direction:     "departures",
		TrainNumber:   "SHU01",
		TrainCategory: "SHUTTLE",
		Destination:   "Stazione Centrale Nord",
		ScheduledTime: "14:00",
		Platform:      "LOBBY",
		Active:        true,
	}
	if err := repo.CreateTrainManualEntry(ctx, ws.ID, entry); err != nil {
		t.Fatalf("CreateTrainManualEntry: %v", err)
	}
	entries, err := repo.ListTrainManualEntries(ctx, b.ID)
	if err != nil || len(entries) != 1 || entries[0].TrainNumber != "SHU01" {
		t.Fatalf("unexpected manual entries: %+v err=%v", entries, err)
	}
}

func TestV240QueueBookingCalendarConcurrencyAndCheckIn(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	loc := &QueueLocation{
		WorkspaceID:   ws.ID,
		Slug:          "clinic-booking",
		Name:          "Medical Desk",
		Timezone:      "UTC",
		DefaultLocale: "it",
		Status:        "open",
		MaxWaiting:    50,
	}
	if err := repo.CreateQueueLocation(ctx, loc, false); err != nil {
		t.Fatalf("CreateQueueLocation: %v", err)
	}
	svc := &QueueService{
		LocationID:     loc.ID,
		WorkspaceID:    ws.ID,
		Code:           "A",
		Name:           "Analisi & Prelievi",
		PriorityWeight: 5,
		Active:         true,
	}
	if err := repo.CreateQueueService(ctx, svc); err != nil {
		t.Fatalf("CreateQueueService: %v", err)
	}

	// Open every day so test is deterministic regardless of wall weekday
	openAllWeek := make([]WeeklyDaySchedule, 7)
	for i := 0; i < 7; i++ {
		openAllWeek[i] = WeeklyDaySchedule{
			DayOfWeek: i,
			Open:      true,
			Ranges:    []BookingTimeRange{{Start: "09:00", End: "12:00"}, {Start: "14:00", End: "16:00"}},
		}
	}
	cfg := &QueueBookingConfig{
		LocationID:             loc.ID,
		WorkspaceID:            ws.ID,
		Enabled:                true,
		BookingMode:            "time_window",
		SlotDurationMin:        30,
		BufferMin:              0,
		MaxBookingsPerSlot:     2,
		MinNoticeMin:           15,
		MaxAdvanceDays:         14,
		CheckinWindowBeforeMin: 30,
		CheckinWindowAfterMin:  15,
		WeeklySchedule:         openAllWeek,
		AutoConfirm:            true,
	}
	if err := repo.UpsertQueueBookingConfig(ctx, cfg); err != nil {
		t.Fatalf("UpsertQueueBookingConfig: %v", err)
	}

	now := time.Now().UTC()
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")
	holiday := now.AddDate(0, 0, 2).Format("2006-01-02")
	specialDay := now.AddDate(0, 0, 3).Format("2006-01-02")

	// Add holiday closure and special shortened hours
	if err := repo.UpsertQueueCalendarException(ctx, &QueueCalendarException{
		LocationID:    loc.ID,
		WorkspaceID:   ws.ID,
		ExceptionDate: holiday,
		IsClosed:      true,
		Note:          "National Holiday",
	}); err != nil {
		t.Fatalf("UpsertQueueCalendarException holiday: %v", err)
	}
	if err := repo.UpsertQueueCalendarException(ctx, &QueueCalendarException{
		LocationID:    loc.ID,
		WorkspaceID:   ws.ID,
		ExceptionDate: specialDay,
		IsClosed:      false,
		CustomRanges:  []BookingTimeRange{{Start: "10:00", End: "11:00"}},
		Note:          "Reduced Hours",
	}); err != nil {
		t.Fatalf("UpsertQueueCalendarException special: %v", err)
	}

	// Verify calendar computation respects breaks, closure, special hours & mode label
	_, _, _, days, err := repo.GetPublicBookingCalendar(ctx, loc.Slug, tomorrow, 4, now)
	if err != nil || len(days) != 4 {
		t.Fatalf("GetPublicBookingCalendar failed: len=%d err=%v", len(days), err)
	}
	if !days[0].Open || days[0].Slots[0].Label != "09:00–09:30" {
		t.Fatalf("expected tomorrow time_window label 09:00–09:30, got %+v", days[0])
	}
	if days[1].Open || days[1].ClosedNote != "National Holiday" {
		t.Fatalf("expected holiday closed, got %+v", days[1])
	}
	if !days[2].Open || len(days[2].Slots) != 2 {
		t.Fatalf("expected 2 slots on specialDay (10:00-11:00 / 30m), got %+v", days[2])
	}

	// Reject past date explicitly
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	_, pastErr := repo.CreateQueueAppointment(ctx, CreateQueueAppointmentInput{
		LocationID:      loc.ID,
		ServiceID:       svc.ID,
		AppointmentDate: yesterday,
		SlotStart:       "09:00",
		CustomerName:    "Past User",
		Now:             now,
	})
	if !errors.Is(pastErr, ErrSlotUnavailable) {
		t.Fatalf("expected ErrSlotUnavailable for past date, got %v", pastErr)
	}

	// Race test: 8 concurrent goroutines compete for max_bookings_per_slot = 2
	var okCount atomic.Int32
	var fullCount atomic.Int32
	var wg sync.WaitGroup
	var firstToken string
	var tokMu sync.Mutex

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ap, bErr := repo.CreateQueueAppointment(ctx, CreateQueueAppointmentInput{
				LocationID:      loc.ID,
				ServiceID:       svc.ID,
				AppointmentDate: tomorrow,
				SlotStart:       "09:00",
				CustomerName:    "Concurrent Guest",
				CustomerEmail:   "guest" + string(rune('0'+idx)) + "@example.com",
				Now:             now,
			})
			if bErr == nil {
				okCount.Add(1)
				tokMu.Lock()
				if firstToken == "" {
					firstToken = ap.ManageToken
				}
				tokMu.Unlock()
			} else if errors.Is(bErr, ErrSlotFull) {
				fullCount.Add(1)
			} else {
				t.Errorf("unexpected error in concurrent booking: %v", bErr)
			}
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 2 || fullCount.Load() != 6 {
		t.Fatalf("expected exactly 2 succeeded and 6 ErrSlotFull, got ok=%d full=%d", okCount.Load(), fullCount.Load())
	}

	// Reschedule first booking to tomorrow 09:30 then check-in inside arrival window -> live prioritized ticket
	resAppt, err := repo.RescheduleQueueAppointmentByToken(ctx, firstToken, tomorrow, "09:30", now)
	if err != nil || resAppt.SlotStart != "09:30" {
		t.Fatalf("reschedule failed: %+v err=%v", resAppt, err)
	}

	checkinAt, _ := time.Parse("2006-01-02 15:04", tomorrow+" 09:20")
	checked, issued, err := repo.CheckInQueueAppointment(ctx, ws.ID, resAppt.ManageToken, true, false, checkinAt)
	if err != nil {
		t.Fatalf("CheckInQueueAppointment failed: %v", err)
	}
	if checked.Status != "checked_in" || issued.Ticket.Priority != svc.PriorityWeight+10 {
		t.Fatalf("unexpected checked-in state/priority: %+v ticket=%+v", checked, issued.Ticket)
	}
}
