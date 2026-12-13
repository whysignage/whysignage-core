package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/workers"
)

type TrainStationDirectoryEntry struct {
	Code                string `json:"code"`
	Name                string `json:"name"`
	City                string `json:"city"`
	Country             string `json:"country"`
	Operator            string `json:"operator"`
	Timezone            string `json:"timezone"`
	RecommendedProvider string `json:"recommended_provider"`
	LicenseBadge        string `json:"license_badge"`
}

var trainStationDirectory = []TrainStationDirectoryEntry{
	// Cross-border / Italy (Swiss Open Data EuroCity/International + Custom CC BY 4.0 / Hotel Shuttle)
	{Code: "Milano Centrale", Name: "Milano Centrale", City: "Milano", Country: "IT", Operator: "FS / SBB EC", Timezone: "Europe/Rome", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (Cross-border OpenData CH)"},
	{Code: "Como S. Giovanni", Name: "Como S. Giovanni", City: "Como", Country: "IT", Operator: "TILO / Trenord / SBB", Timezone: "Europe/Rome", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (OpenData CH)"},
	{Code: "Domodossola", Name: "Domodossola", City: "Domodossola", Country: "IT", Operator: "BLS / SBB / FS", Timezone: "Europe/Rome", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (OpenData CH)"},
	{Code: "Roma Termini", Name: "Roma Termini", City: "Roma", Country: "IT", Operator: "Trenitalia / Italo", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Firenze S.M.N.", Name: "Firenze Santa Maria Novella", City: "Firenze", Country: "IT", Operator: "Trenitalia / Italo", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Venezia S. Lucia", Name: "Venezia Santa Lucia", City: "Venezia", Country: "IT", Operator: "FS / SBB EC / Italo", Timezone: "Europe/Rome", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (Cross-border OpenData CH)"},
	{Code: "Torino Porta Nuova", Name: "Torino Porta Nuova", City: "Torino", Country: "IT", Operator: "FS / SNCF", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Bologna Centrale", Name: "Bologna Centrale", City: "Bologna", Country: "IT", Operator: "Trenitalia / Italo", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Napoli Centrale", Name: "Napoli Centrale", City: "Napoli", Country: "IT", Operator: "Trenitalia / Italo", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Verona Porta Nuova", Name: "Verona Porta Nuova", City: "Verona", Country: "IT", Operator: "FS / ÖBB / DB", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},
	{Code: "Genova Piazza Principe", Name: "Genova Piazza Principe", City: "Genova", Country: "IT", Operator: "FS / SBB EC", Timezone: "Europe/Rome", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (Cross-border OpenData CH)"},
	{Code: "Bari Centrale", Name: "Bari Centrale", City: "Bari", Country: "IT", Operator: "Trenitalia", Timezone: "Europe/Rome", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed / Hotel Shuttle"},

	// Switzerland — Free Commercial OpenData (transport.opendata.ch / opentransportdata.swiss)
	{Code: "Zürich HB", Name: "Zürich HB", City: "Zürich", Country: "CH", Operator: "SBB CFF FFS", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Genève", Name: "Genève Cornavin", City: "Genève", Country: "CH", Operator: "SBB / TGV Lyria", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Basel SBB", Name: "Basel SBB", City: "Basel", Country: "CH", Operator: "SBB / DB / SNCF", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Bern", Name: "Bern", City: "Bern", Country: "CH", Operator: "SBB / BLS", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Lugano", Name: "Lugano", City: "Lugano", Country: "CH", Operator: "SBB / TILO", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Luzern", Name: "Luzern", City: "Luzern", Country: "CH", Operator: "SBB / Zentralbahn", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Brig", Name: "Brig", City: "Brig", Country: "CH", Operator: "SBB / BLS / MGB", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Interlaken Ost", Name: "Interlaken Ost", City: "Interlaken", Country: "CH", Operator: "BLS / BOB", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "St. Moritz", Name: "St. Moritz", City: "St. Moritz", Country: "CH", Operator: "RhB", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},
	{Code: "Chiasso", Name: "Chiasso", City: "Chiasso", Country: "CH", Operator: "SBB / TILO", Timezone: "Europe/Zurich", RecommendedProvider: "swiss_opendata", LicenseBadge: "Free Commercial (opentransportdata.swiss)"},

	// Finland — Fintraffic Digitraffic CC BY 4.0
	{Code: "HKI", Name: "Helsinki Central (HKI)", City: "Helsinki", Country: "FI", Operator: "VR", Timezone: "Europe/Helsinki", RecommendedProvider: "digitraffic_fi", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "TPE", Name: "Tampere (TPE)", City: "Tampere", Country: "FI", Operator: "VR", Timezone: "Europe/Helsinki", RecommendedProvider: "digitraffic_fi", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "TKU", Name: "Turku (TKU)", City: "Turku", Country: "FI", Operator: "VR", Timezone: "Europe/Helsinki", RecommendedProvider: "digitraffic_fi", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "OUL", Name: "Oulu (OUL)", City: "Oulu", Country: "FI", Operator: "VR", Timezone: "Europe/Helsinki", RecommendedProvider: "digitraffic_fi", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "ROI", Name: "Rovaniemi (ROI)", City: "Rovaniemi", Country: "FI", Operator: "VR", Timezone: "Europe/Helsinki", RecommendedProvider: "digitraffic_fi", LicenseBadge: "CC BY 4.0 Free Commercial"},

	// Belgium — iRail / NMBS-SNCB CC BY 4.0
	{Code: "Brussels-Midi", Name: "Brussels-Midi / Brussel-Zuid", City: "Brussels", Country: "BE", Operator: "SNCB / Eurostar / Thalys", Timezone: "Europe/Brussels", RecommendedProvider: "irail_be", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "Brussels-Central", Name: "Brussels-Central / Brussel-Centraal", City: "Brussels", Country: "BE", Operator: "SNCB-NMBS", Timezone: "Europe/Brussels", RecommendedProvider: "irail_be", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "Antwerpen-Centraal", Name: "Antwerpen-Centraal", City: "Antwerp", Country: "BE", Operator: "SNCB-NMBS", Timezone: "Europe/Brussels", RecommendedProvider: "irail_be", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "Gent-Sint-Pieters", Name: "Gent-Sint-Pieters", City: "Ghent", Country: "BE", Operator: "SNCB-NMBS", Timezone: "Europe/Brussels", RecommendedProvider: "irail_be", LicenseBadge: "CC BY 4.0 Free Commercial"},
	{Code: "Brugge", Name: "Brugge", City: "Bruges", Country: "BE", Operator: "SNCB-NMBS", Timezone: "Europe/Brussels", RecommendedProvider: "irail_be", LicenseBadge: "CC BY 4.0 Free Commercial"},

	// Norway — Entur NLOD
	{Code: "NSR:StopPlace:59872", Name: "Oslo S (Oslo Sentralstasjon)", City: "Oslo", Country: "NO", Operator: "Vy / Flytoget / SJ", Timezone: "Europe/Oslo", RecommendedProvider: "entur_no", LicenseBadge: "NLOD Free Commercial"},
	{Code: "NSR:StopPlace:59983", Name: "Bergen Stasjon", City: "Bergen", Country: "NO", Operator: "Vy", Timezone: "Europe/Oslo", RecommendedProvider: "entur_no", LicenseBadge: "NLOD Free Commercial"},
	{Code: "NSR:StopPlace:60053", Name: "Trondheim S", City: "Trondheim", Country: "NO", Operator: "SJ Norge / Vy", Timezone: "Europe/Oslo", RecommendedProvider: "entur_no", LicenseBadge: "NLOD Free Commercial"},
	{Code: "NSR:StopPlace:58211", Name: "Oslo Lufthavn (Gardermoen Rail)", City: "Oslo", Country: "NO", Operator: "Flytoget / Vy", Timezone: "Europe/Oslo", RecommendedProvider: "entur_no", LicenseBadge: "NLOD Free Commercial"},

	// France / Germany / Netherlands / Austria / UK / Spain / Global (BYO Key or OpenData CH Cross-border)
	{Code: "stop_area:SNCF:87686006", Name: "Paris Gare de Lyon", City: "Paris", Country: "FR", Operator: "SNCF / TGV / Frecciarossa", Timezone: "Europe/Paris", RecommendedProvider: "sncf_byo", LicenseBadge: "BYO Free SNCF API Key"},
	{Code: "stop_area:SNCF:87271007", Name: "Paris Gare du Nord", City: "Paris", Country: "FR", Operator: "SNCF / Eurostar", Timezone: "Europe/Paris", RecommendedProvider: "sncf_byo", LicenseBadge: "BYO Free SNCF API Key"},
	{Code: "stop_area:SNCF:87723197", Name: "Lyon Part-Dieu", City: "Lyon", Country: "FR", Operator: "SNCF / TGV", Timezone: "Europe/Paris", RecommendedProvider: "sncf_byo", LicenseBadge: "BYO Free SNCF API Key"},
	{Code: "8000105", Name: "Frankfurt (Main) Hbf", City: "Frankfurt", Country: "DE", Operator: "DB Fernverkehr", Timezone: "Europe/Berlin", RecommendedProvider: "db_byo", LicenseBadge: "BYO DB API / OpenData CH ICE"},
	{Code: "8000261", Name: "München Hbf", City: "Munich", Country: "DE", Operator: "DB / ÖBB", Timezone: "Europe/Berlin", RecommendedProvider: "db_byo", LicenseBadge: "BYO DB API"},
	{Code: "8011160", Name: "Berlin Hbf", City: "Berlin", Country: "DE", Operator: "DB / S-Bahn", Timezone: "Europe/Berlin", RecommendedProvider: "db_byo", LicenseBadge: "BYO DB API"},
	{Code: "8000096", Name: "Stuttgart Hbf", City: "Stuttgart", Country: "DE", Operator: "DB / ICE", Timezone: "Europe/Berlin", RecommendedProvider: "db_byo", LicenseBadge: "BYO DB API"},
	{Code: "ASD", Name: "Amsterdam Centraal", City: "Amsterdam", Country: "NL", Operator: "NS / Eurostar", Timezone: "Europe/Amsterdam", RecommendedProvider: "ns_byo", LicenseBadge: "BYO NS Portal API Key"},
	{Code: "RTD", Name: "Rotterdam Centraal", City: "Rotterdam", Country: "NL", Operator: "NS / Eurostar", Timezone: "Europe/Amsterdam", RecommendedProvider: "ns_byo", LicenseBadge: "BYO NS Portal API Key"},
	{Code: "Wien Hbf", Name: "Wien Hauptbahnhof", City: "Vienna", Country: "AT", Operator: "ÖBB Railjet", Timezone: "Europe/Vienna", RecommendedProvider: "swiss_opendata", LicenseBadge: "Cross-border OpenData CH / Custom"},
	{Code: "STP", Name: "London St Pancras International", City: "London", Country: "GB", Operator: "Eurostar / EMR / Southeastern", Timezone: "Europe/London", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed"},
	{Code: "MAD-ATOCHA", Name: "Madrid Puerta de Atocha", City: "Madrid", Country: "ES", Operator: "Renfe AVE / Iryo / Ouigo", Timezone: "Europe/Madrid", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed"},
	{Code: "BCN-SANTS", Name: "Barcelona Sants", City: "Barcelona", Country: "ES", Operator: "Renfe / TGV / Iryo", Timezone: "Europe/Madrid", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed"},
	{Code: "TYO", Name: "Tokyo Station", City: "Tokyo", Country: "JP", Operator: "JR East / Shinkansen", Timezone: "Asia/Tokyo", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed"},
	{Code: "NYP", Name: "New York Penn Station", City: "New York", Country: "US", Operator: "Amtrak / NJT / LIRR", Timezone: "America/New_York", RecommendedProvider: "demo", LicenseBadge: "Demo + Custom Feed"},
}

// SearchTrainStationDirectory filters curated global railway stations by code, city, name, or country.
func SearchTrainStationDirectory(q string) []TrainStationDirectoryEntry {
	needle := strings.ToLower(strings.TrimSpace(q))
	if needle == "" {
		return trainStationDirectory
	}
	out := make([]TrainStationDirectoryEntry, 0, 16)
	for _, st := range trainStationDirectory {
		hay := strings.ToLower(st.Code + " " + st.Name + " " + st.City + " " + st.Country + " " + st.Operator)
		if strings.Contains(hay, needle) {
			out = append(out, st)
		}
	}
	return out
}

// SetTrainHTTPClient overrides the outbound HTTP client used for live train connectors (primarily for unit tests).
func (s *Server) SetTrainHTTPClient(c *http.Client) {
	if c != nil {
		s.trainHTTP = c
	}
}

func (s *Server) getTrainHTTPClient() *http.Client {
	if s.trainHTTP != nil {
		return s.trainHTTP
	}
	return netguard.NewHTTPClient(8*time.Second, netguard.AllowPrivateURLs())
}

func (s *Server) encryptTrainKey(workspaceID, boardID, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "••••••••" {
		return "", nil
	}
	return workers.EncryptAESVaultSecret(s.jwtSecret, workspaceID, "train:"+boardID, trimmed)
}

func (s *Server) decryptTrainKey(workspaceID, boardID, enc string) string {
	if strings.TrimSpace(enc) == "" {
		return ""
	}
	plain, err := workers.DecryptAESVaultSecret(s.jwtSecret, workspaceID, "train:"+boardID, enc)
	if err != nil {
		return ""
	}
	return plain
}

func (s *Server) fetchTrainBoardSnapshot(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	switch b.Provider {
	case "swiss_opendata":
		return s.fetchSwissOpenDataTrains(ctx, b)
	case "digitraffic_fi":
		return s.fetchDigitrafficFITrains(ctx, b)
	case "irail_be":
		return s.fetchIRailBETrains(ctx, b)
	case "entur_no":
		return s.fetchEnturNOTrains(ctx, b)
	case "sncf_byo":
		return s.fetchSNCFBYOTrains(ctx, b)
	case "db_byo":
		return s.fetchDBBYOTrains(ctx, b)
	case "ns_byo":
		return s.fetchNSBYOTrains(ctx, b)
	case "custom_feed":
		return s.fetchCustomTrainFeed(ctx, b)
	default:
		return buildDemoTrainSnapshot(b), nil
	}
}

func buildDemoTrainSnapshot(b *db.TrainBoard) *db.TrainSnapshot {
	tzLoc, err := time.LoadLocation(strings.TrimSpace(b.Timezone))
	if err != nil || tzLoc == nil {
		tzLoc = time.UTC
	}
	base := time.Now().In(tzLoc)

	type sampleRoute struct {
		Num, Cat, Op, Dest, Plat, St string
		OffsetMin, Delay             int
		Dir                          string
	}
	var routes []sampleRoute
	switch strings.ToUpper(b.Country) {
	case "CH":
		routes = []sampleRoute{
			{"IC 1074", "IC", "SBB CFF FFS", "Zürich HB", "4", "BOARDING", 7, 0, "departures"},
			{"EC 158", "EC", "SBB / Trenitalia", "Milano Centrale", "2", "ON TIME", 16, 0, "departures"},
			{"IR 2318", "IR", "SBB", "Basel SBB", "6", "DELAYED", 24, 6, "departures"},
			{"TGV 9214", "TGV", "Lyria", "Paris Gare de Lyon", "3", "ON TIME", 35, 0, "departures"},
			{"IC 821", "IC", "SBB", "Lugano", "5", "ON TIME", 19, 0, "arrivals"},
		}
	case "FI":
		routes = []sampleRoute{
			{"IC 27", "IC", "VR", "Tampere / Oulu", "7", "BOARDING", 6, 0, "departures"},
			{"S 84", "PEN", "VR", "Turku Satama", "3", "ON TIME", 18, 0, "departures"},
			{"IC 265", "IC", "VR", "Rovaniemi", "9", "DELAYED", 32, 8, "departures"},
			{"IC 142", "IC", "VR", "Helsinki HKI", "2", "ON TIME", 14, 0, "arrivals"},
		}
	case "NO":
		routes = []sampleRoute{
			{"FLY1", "FLY", "Flytoget", "Oslo Lufthavn", "11", "BOARDING", 5, 0, "departures"},
			{"R12", "REG", "Vy", "Kongsberg", "6", "ON TIME", 14, 0, "departures"},
			{"F4", "EXP", "Vy", "Bergen", "3", "ON TIME", 29, 0, "departures"},
			{"RE10", "REG", "Vy", "Lillehammer", "4", "DELAYED", 22, 5, "arrivals"},
		}
	case "BE":
		routes = []sampleRoute{
			{"IC 2031", "IC", "SNCB-NMBS", "Antwerpen-Centraal", "10", "BOARDING", 8, 0, "departures"},
			{"EST 9132", "EST", "Eurostar", "London St Pancras", "2", "ON TIME", 21, 0, "departures"},
			{"IC 531", "IC", "SNCB-NMBS", "Gent / Brugge", "6", "DELAYED", 28, 7, "departures"},
			{"TH 9340", "TH", "Eurostar Red", "Paris Nord", "4", "ON TIME", 17, 0, "arrivals"},
		}
	default:
		routes = []sampleRoute{
			{"FR 9614", "FR", "Trenitalia", "Roma Termini", "7", "BOARDING", 8, 0, "departures"},
			{"IT 9921", "IT", "Italo NTV", "Firenze / Napoli", "12", "ON TIME", 15, 0, "departures"},
			{"EC 158", "EC", "SBB / Trenitalia", "Zürich HB", "4", "DELAYED", 24, 9, "departures"},
			{"FR 9722", "FR", "Trenitalia", "Venezia S. Lucia", "9", "ON TIME", 33, 0, "departures"},
			{"RE 2558", "REG", "Trenord", "Como S. Giovanni", "18", "ON TIME", 41, 0, "departures"},
			{"FR 9611", "FR", "Trenitalia", "Torino Porta Nuova", "5", "ON TIME", 14, 0, "arrivals"},
		}
	}

	rows := make([]db.TrainDepartureRow, 0, len(routes))
	for i, rt := range routes {
		schedTS := base.Add(time.Duration(rt.OffsetMin) * time.Minute)
		estTS := schedTS.Add(time.Duration(rt.Delay) * time.Minute)
		rows = append(rows, db.TrainDepartureRow{
			ID:            fmt.Sprintf("demo-%d-%s", i, rt.Num),
			BoardID:       b.ID,
			Direction:     rt.Dir,
			TrainNumber:   rt.Num,
			TrainCategory: rt.Cat,
			Operator:      rt.Op,
			Destination:   rt.Dest,
			ScheduledTime: schedTS.Format("15:04"),
			EstimatedTime: estTS.Format("15:04"),
			Platform:      rt.Plat,
			Status:        rt.St,
			DelayMinutes:  rt.Delay,
			Active:        true,
		})
	}
	return finalizeTrainSnapshot("demo", "WhySignage Deterministic Rail Simulator", rows)
}

func finalizeTrainSnapshot(provider, attribution string, rows []db.TrainDepartureRow) *db.TrainSnapshot {
	snap := &db.TrainSnapshot{
		Provider:    provider,
		Attribution: attribution,
		FetchedAt:   time.Now().UTC().Format(time.RFC3339),
		Departures:  rows,
	}
	raw, _ := json.Marshal(rows)
	snap.PayloadSHA256 = sha256HexBytes(raw)
	return snap
}

func formatTrainClock(unixSec int64, isoStr string, tz *time.Location) string {
	if tz == nil {
		tz = time.UTC
	}
	if unixSec > 0 {
		return time.Unix(unixSec, 0).In(tz).Format("15:04")
	}
	s := strings.TrimSpace(isoStr)
	if s == "" {
		return "--:--"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "20060102T150405", "2006-01-02 15:04:05"} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.In(tz).Format("15:04")
		}
	}
	if len(s) >= 5 && s[2] == ':' {
		return s[:5]
	}
	return "--:--"
}

func trainTZ(b *db.TrainBoard) *time.Location {
	if loc, err := time.LoadLocation(strings.TrimSpace(b.Timezone)); err == nil && loc != nil {
		return loc
	}
	return time.UTC
}

// 1. Switzerland Open Data — transport.opendata.ch (opentransportdata.swiss)
func (s *Server) fetchSwissOpenDataTrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	station := strings.TrimSpace(b.StationCode)
	if station == "" {
		station = strings.TrimSpace(b.StationName)
	}
	if station == "" {
		return nil, errors.New("station_code is required for swiss_opendata")
	}
	typ := "departure"
	if b.Direction == "arrivals" {
		typ = "arrival"
	}
	limit := b.MaxRows
	if limit < 5 || limit > 40 {
		limit = 15
	}
	u := fmt.Sprintf("https://transport.opendata.ch/v1/stationboard?station=%s&limit=%d&type=%s",
		url.QueryEscape(station), limit, typ)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage-TrainFIDS/2.39")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("swiss_opendata HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Stationboard []struct {
			Name     string `json:"name"`
			Category string `json:"category"`
			Number   string `json:"number"`
			Operator string `json:"operator"`
			To       string `json:"to"`
			Stop     struct {
				Departure          string `json:"departure"`
				DepartureTimestamp int64  `json:"departureTimestamp"`
				Arrival            string `json:"arrival"`
				ArrivalTimestamp   int64  `json:"arrivalTimestamp"`
				Delay              *int   `json:"delay"`
				Platform           string `json:"platform"`
				Prognosis          struct {
					Platform  string `json:"platform"`
					Departure string `json:"departure"`
				} `json:"prognosis"`
			} `json:"stop"`
		} `json:"stationboard"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	dir := "departures"
	if b.Direction == "arrivals" {
		dir = "arrivals"
	}
	rows := make([]db.TrainDepartureRow, 0, len(payload.Stationboard))
	for i, item := range payload.Stationboard {
		sched := formatTrainClock(item.Stop.DepartureTimestamp, item.Stop.Departure, tz)
		if dir == "arrivals" && item.Stop.Arrival != "" {
			sched = formatTrainClock(item.Stop.ArrivalTimestamp, item.Stop.Arrival, tz)
		}
		delay := 0
		if item.Stop.Delay != nil {
			delay = *item.Stop.Delay
		}
		est := sched
		if item.Stop.Prognosis.Departure != "" {
			est = formatTrainClock(0, item.Stop.Prognosis.Departure, tz)
		} else if delay > 0 && item.Stop.DepartureTimestamp > 0 {
			est = formatTrainClock(item.Stop.DepartureTimestamp+int64(delay*60), "", tz)
		}
		plat := strings.TrimSpace(item.Stop.Prognosis.Platform)
		if plat == "" {
			plat = strings.TrimSpace(item.Stop.Platform)
		}
		st := "ON TIME"
		if delay > 0 {
			st = "DELAYED"
		}
		num := strings.TrimSpace(item.Category + " " + item.Number)
		if num == "" {
			num = strings.TrimSpace(item.Name)
		}
		rows = append(rows, db.TrainDepartureRow{
			ID:            fmt.Sprintf("ch-%d-%s", i, num),
			BoardID:       b.ID,
			Direction:     dir,
			TrainNumber:   num,
			TrainCategory: strings.ToUpper(strings.TrimSpace(item.Category)),
			Operator:      item.Operator,
			Destination:   item.To,
			StationCode:   station,
			ScheduledTime: sched,
			EstimatedTime: est,
			Platform:      plat,
			Status:        st,
			DelayMinutes:  delay,
			Active:        true,
		})
	}
	return finalizeTrainSnapshot("swiss_opendata", "Open Data Switzerland · opentransportdata.swiss (Free Commercial)", rows), nil
}

// 2. Finland Fintraffic Digitraffic — CC BY 4.0 Commercial Free
func (s *Server) fetchDigitrafficFITrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	code := strings.ToUpper(strings.TrimSpace(b.StationCode))
	if code == "" {
		code = "HKI"
	}
	u := fmt.Sprintf("https://rata.digitraffic.fi/api/v1/live-trains/station/%s?arrived_trains=4&arriving_trains=15&departed_trains=4&departing_trains=15",
		url.PathEscape(code))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage-TrainFIDS/2.39")
	req.Header.Set("Digitraffic-User", "WhySignage-TrainFIDS/2.39")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("digitraffic_fi HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var trains []struct {
		TrainNumber   int    `json:"trainNumber"`
		TrainType     string `json:"trainType"`
		TrainCategory string `json:"trainCategory"`
		Cancelled     bool   `json:"cancelled"`
		TimeTableRows []struct {
			StationShortCode    string `json:"stationShortCode"`
			Type                string `json:"type"` // DEPARTURE | ARRIVAL
			CommercialStop      bool   `json:"commercialStop"`
			CommercialTrack     string `json:"commercialTrack"`
			ScheduledTime       string `json:"scheduledTime"`
			LiveEstimateTime    string `json:"liveEstimateTime"`
			ActualTime          string `json:"actualTime"`
			DifferenceInMinutes int    `json:"differenceInMinutes"`
		} `json:"timeTableRows"`
	}
	if err := json.Unmarshal(body, &trains); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	rows := make([]db.TrainDepartureRow, 0, len(trains))
	for _, tr := range trains {
		if len(tr.TimeTableRows) == 0 {
			continue
		}
		origin := tr.TimeTableRows[0].StationShortCode
		dest := tr.TimeTableRows[len(tr.TimeTableRows)-1].StationShortCode
		for _, ttr := range tr.TimeTableRows {
			if !strings.EqualFold(ttr.StationShortCode, code) {
				continue
			}
			dir := "departures"
			targetCity := dest
			if strings.EqualFold(ttr.Type, "ARRIVAL") {
				dir = "arrivals"
				targetCity = origin
			}
			if b.Direction != "both" && dir != b.Direction {
				continue
			}
			sched := formatTrainClock(0, ttr.ScheduledTime, tz)
			est := sched
			if ttr.LiveEstimateTime != "" {
				est = formatTrainClock(0, ttr.LiveEstimateTime, tz)
			}
			st := "ON TIME"
			if tr.Cancelled {
				st = "CANCELLED"
			} else if ttr.DifferenceInMinutes > 0 {
				st = "DELAYED"
			}
			rows = append(rows, db.TrainDepartureRow{
				ID:            fmt.Sprintf("fi-%d-%s", tr.TrainNumber, dir),
				BoardID:       b.ID,
				Direction:     dir,
				TrainNumber:   fmt.Sprintf("%s %d", strings.TrimSpace(tr.TrainType), tr.TrainNumber),
				TrainCategory: strings.ToUpper(strings.TrimSpace(tr.TrainType)),
				Operator:      "VR / Fintraffic",
				Destination:   targetCity,
				StationCode:   code,
				ScheduledTime: sched,
				EstimatedTime: est,
				Platform:      strings.TrimSpace(ttr.CommercialTrack),
				Status:        st,
				DelayMinutes:  ttr.DifferenceInMinutes,
				Active:        true,
			})
			break
		}
	}
	return finalizeTrainSnapshot("digitraffic_fi", "Fintraffic Digitraffic · CC BY 4.0", rows), nil
}

// 3. Belgium iRail / NMBS-SNCB — CC BY 4.0 Commercial Free
func (s *Server) fetchIRailBETrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	station := strings.TrimSpace(b.StationCode)
	if station == "" {
		station = "Brussels-Central"
	}
	arrdep := "departure"
	if b.Direction == "arrivals" {
		arrdep = "arrival"
	}
	u := fmt.Sprintf("https://api.irail.be/liveboard/?station=%s&arrdep=%s&format=json&alerts=false",
		url.QueryEscape(station), arrdep)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignage-TrainFIDS/2.39 (https://github.com/whysignage)")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("irail_be HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	type irailItem struct {
		Station  string `json:"station"`
		Time     string `json:"time"`
		Delay    string `json:"delay"`
		Platform string `json:"platform"`
		Vehicle  string `json:"vehicle"`
		Canceled string `json:"canceled"`
	}
	var payload struct {
		Departures struct {
			Departure []irailItem `json:"departure"`
		} `json:"departures"`
		Arrivals struct {
			Arrival []irailItem `json:"arrival"`
		} `json:"arrivals"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	items := payload.Departures.Departure
	dir := "departures"
	if b.Direction == "arrivals" {
		items = payload.Arrivals.Arrival
		dir = "arrivals"
	}
	rows := make([]db.TrainDepartureRow, 0, len(items))
	for i, it := range items {
		sec, _ := strconv.ParseInt(strings.TrimSpace(it.Time), 10, 64)
		delaySec, _ := strconv.Atoi(strings.TrimSpace(it.Delay))
		delayMin := delaySec / 60
		sched := formatTrainClock(sec, "", tz)
		est := formatTrainClock(sec+int64(delaySec), "", tz)
		veh := strings.TrimPrefix(it.Vehicle, "BE.NMBS.")
		cat := "REG"
		if len(veh) >= 2 && veh[0] >= 'A' && veh[0] <= 'Z' {
			for k := 0; k < len(veh); k++ {
				if veh[k] >= '0' && veh[k] <= '9' {
					cat = veh[:k]
					break
				}
			}
		}
		st := "ON TIME"
		if it.Canceled == "1" {
			st = "CANCELLED"
		} else if delayMin > 0 {
			st = "DELAYED"
		}
		rows = append(rows, db.TrainDepartureRow{
			ID:            fmt.Sprintf("be-%d-%s", i, veh),
			BoardID:       b.ID,
			Direction:     dir,
			TrainNumber:   veh,
			TrainCategory: cat,
			Operator:      "SNCB-NMBS",
			Destination:   it.Station,
			StationCode:   station,
			ScheduledTime: sched,
			EstimatedTime: est,
			Platform:      it.Platform,
			Status:        st,
			DelayMinutes:  delayMin,
			Active:        true,
		})
	}
	return finalizeTrainSnapshot("irail_be", "iRail / NMBS-SNCB · CC BY 4.0", rows), nil
}

// 4. Norway Entur — NLOD Commercial Free GraphQL
func (s *Server) fetchEnturNOTrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	stopID := strings.TrimSpace(b.StationCode)
	if stopID == "" {
		stopID = "NSR:StopPlace:59872"
	}
	limit := b.MaxRows
	if limit < 5 || limit > 40 {
		limit = 15
	}
	query := fmt.Sprintf(`{"query":"{ stopPlace(id: %q) { id name estimatedCalls(timeRange: 7200, numberOfDepartures: %d) { realtime aimedDepartureTime expectedDepartureTime cancellation quay { publicCode } destinationDisplay { frontText } serviceJourney { line { publicCode name transportMode } } } } }"}`,
		stopID, limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.entur.io/journey-planner/v3/graphql", bytes.NewBufferString(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("ET-Client-Name", "whysignage-train-fids")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("entur_no HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data struct {
			StopPlace *struct {
				EstimatedCalls []struct {
					Realtime              bool   `json:"realtime"`
					AimedDepartureTime    string `json:"aimedDepartureTime"`
					ExpectedDepartureTime string `json:"expectedDepartureTime"`
					Cancellation          bool   `json:"cancellation"`
					Quay                  struct {
						PublicCode string `json:"publicCode"`
					} `json:"quay"`
					DestinationDisplay struct {
						FrontText string `json:"frontText"`
					} `json:"destinationDisplay"`
					ServiceJourney struct {
						Line struct {
							PublicCode    string `json:"publicCode"`
							Name          string `json:"name"`
							TransportMode string `json:"transportMode"`
						} `json:"line"`
					} `json:"serviceJourney"`
				} `json:"estimatedCalls"`
			} `json:"stopPlace"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	rows := make([]db.TrainDepartureRow, 0)
	if payload.Data.StopPlace != nil {
		for i, c := range payload.Data.StopPlace.EstimatedCalls {
			sched := formatTrainClock(0, c.AimedDepartureTime, tz)
			est := formatTrainClock(0, c.ExpectedDepartureTime, tz)
			delayMin := 0
			if tAim, err1 := time.Parse(time.RFC3339, c.AimedDepartureTime); err1 == nil {
				if tExp, err2 := time.Parse(time.RFC3339, c.ExpectedDepartureTime); err2 == nil {
					delayMin = int(tExp.Sub(tAim).Minutes())
					if delayMin < 0 {
						delayMin = 0
					}
				}
			}
			st := "ON TIME"
			if c.Cancellation {
				st = "CANCELLED"
			} else if delayMin > 0 {
				st = "DELAYED"
			}
			code := strings.TrimSpace(c.ServiceJourney.Line.PublicCode)
			if code == "" {
				code = fmt.Sprintf("NO-%d", i+1)
			}
			rows = append(rows, db.TrainDepartureRow{
				ID:            fmt.Sprintf("no-%d-%s", i, code),
				BoardID:       b.ID,
				Direction:     "departures",
				TrainNumber:   code,
				TrainCategory: "REG",
				Operator:      "Entur / Vy",
				Destination:   c.DestinationDisplay.FrontText,
				StationCode:   stopID,
				ScheduledTime: sched,
				EstimatedTime: est,
				Platform:      c.Quay.PublicCode,
				Status:        st,
				DelayMinutes:  delayMin,
				Active:        true,
			})
		}
	}
	return finalizeTrainSnapshot("entur_no", "Entur Norway · NLOD (Free Commercial)", rows), nil
}

// 5. BYO Connectors: SNCF Navitia, DB Timetables, NS Reisinformatie
func (s *Server) fetchSNCFBYOTrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	token := s.decryptTrainKey(b.WorkspaceID, b.ID, b.APIKeyEnc)
	if token == "" {
		return nil, errors.New("SNCF Navitia API key not configured")
	}
	stopArea := strings.TrimSpace(b.StationCode)
	if stopArea == "" {
		stopArea = "stop_area:SNCF:87686006"
	}
	u := fmt.Sprintf("https://api.sncf.com/v1/coverage/sncf/stop_areas/%s/departures?count=%d", url.PathEscape(stopArea), maxInt(b.MaxRows, 12))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(token, "")
	req.Header.Set("User-Agent", "WhySignage-TrainFIDS/2.39")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sncf_byo HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Departures []struct {
			DisplayInformations struct {
				CommercialMode string `json:"commercial_mode"`
				Headsign       string `json:"headsign"`
				Direction      string `json:"direction"`
				Network        string `json:"network"`
			} `json:"display_informations"`
			StopDateTime struct {
				DepartureDateTime     string `json:"departure_date_time"`
				BaseDepartureDateTime string `json:"base_departure_date_time"`
			} `json:"stop_date_time"`
		} `json:"departures"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	rows := make([]db.TrainDepartureRow, 0, len(payload.Departures))
	for i, d := range payload.Departures {
		sched := formatTrainClock(0, d.StopDateTime.BaseDepartureDateTime, tz)
		est := formatTrainClock(0, d.StopDateTime.DepartureDateTime, tz)
		st := "ON TIME"
		if est != "--:--" && sched != "--:--" && est != sched {
			st = "DELAYED"
		}
		cat := strings.ToUpper(strings.TrimSpace(d.DisplayInformations.CommercialMode))
		if cat == "" {
			cat = "TGV"
		}
		rows = append(rows, db.TrainDepartureRow{
			ID:            fmt.Sprintf("sncf-%d", i),
			BoardID:       b.ID,
			Direction:     "departures",
			TrainNumber:   strings.TrimSpace(cat + " " + d.DisplayInformations.Headsign),
			TrainCategory: cat,
			Operator:      d.DisplayInformations.Network,
			Destination:   d.DisplayInformations.Direction,
			StationCode:   stopArea,
			ScheduledTime: sched,
			EstimatedTime: est,
			Status:        st,
			Active:        true,
		})
	}
	return finalizeTrainSnapshot("sncf_byo", "SNCF Open Data · BYO API", rows), nil
}

func (s *Server) fetchDBBYOTrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	apiKey := s.decryptTrainKey(b.WorkspaceID, b.ID, b.APIKeyEnc)
	clientID := strings.TrimSpace(b.APIClientID)
	if apiKey == "" || clientID == "" {
		return nil, errors.New("DB API Client-Id and Api-Key are required")
	}
	eva := strings.TrimSpace(b.StationCode)
	if eva == "" {
		eva = "8000105"
	}
	now := time.Now().In(trainTZ(b))
	u := fmt.Sprintf("https://apis.deutschebahn.com/db-api-marketplace/apis/timetables/v1/plan/%s/%s/%s",
		url.PathEscape(eva), now.Format("060102"), now.Format("15"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("DB-Client-Id", clientID)
	req.Header.Set("DB-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("db_byo HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	// Support JSON-mapped timetable responses or fallback parser
	rows, err := parseGenericTrainJSON(body, b.ID, "departures")
	if err != nil {
		return nil, err
	}
	return finalizeTrainSnapshot("db_byo", "Deutsche Bahn API · BYO Key", rows), nil
}

func (s *Server) fetchNSBYOTrains(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	subKey := s.decryptTrainKey(b.WorkspaceID, b.ID, b.APIKeyEnc)
	if subKey == "" {
		return nil, errors.New("NS Subscription Key is required")
	}
	station := strings.TrimSpace(b.StationCode)
	if station == "" {
		station = "ASD"
	}
	u := fmt.Sprintf("https://gateway.apiportal.ns.nl/reisinformatie-api/api/v2/departures?station=%s", url.QueryEscape(station))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Ocp-Apim-Subscription-Key", subKey)
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ns_byo HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Payload struct {
			Departures []struct {
				Direction       string `json:"direction"`
				Name            string `json:"name"`
				PlannedDateTime string `json:"plannedDateTime"`
				ActualDateTime  string `json:"actualDateTime"`
				PlannedTrack    string `json:"plannedTrack"`
				ActualTrack     string `json:"actualTrack"`
				TrainCategory   string `json:"trainCategory"`
				Cancelled       bool   `json:"cancelled"`
			} `json:"departures"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	tz := trainTZ(b)
	rows := make([]db.TrainDepartureRow, 0, len(payload.Payload.Departures))
	for i, d := range payload.Payload.Departures {
		sched := formatTrainClock(0, d.PlannedDateTime, tz)
		est := formatTrainClock(0, d.ActualDateTime, tz)
		plat := d.ActualTrack
		if plat == "" {
			plat = d.PlannedTrack
		}
		st := "ON TIME"
		if d.Cancelled {
			st = "CANCELLED"
		} else if est != "--:--" && sched != "--:--" && est != sched {
			st = "DELAYED"
		}
		rows = append(rows, db.TrainDepartureRow{
			ID:            fmt.Sprintf("ns-%d", i),
			BoardID:       b.ID,
			Direction:     "departures",
			TrainNumber:   d.Name,
			TrainCategory: strings.ToUpper(d.TrainCategory),
			Operator:      "NS",
			Destination:   d.Direction,
			StationCode:   station,
			ScheduledTime: sched,
			EstimatedTime: est,
			Platform:      plat,
			Status:        st,
			Active:        true,
		})
	}
	return finalizeTrainSnapshot("ns_byo", "NS Reisinformatie · BYO Key", rows), nil
}

// 6. Custom JSON / Regional Open-Data / GTFS-RT-JSON Feed (SSRF protected via netguard)
func (s *Server) fetchCustomTrainFeed(ctx context.Context, b *db.TrainBoard) (*db.TrainSnapshot, error) {
	feedURL := strings.TrimSpace(b.CustomFeedURL)
	if feedURL == "" {
		return nil, errors.New("custom_feed_url is required")
	}
	if err := netguard.ValidateURL(feedURL, netguard.AllowPrivateURLs()); err != nil {
		return nil, fmt.Errorf("blocked custom_feed_url: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	if apiKey := s.decryptTrainKey(b.WorkspaceID, b.ID, b.APIKeyEnc); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	req.Header.Set("User-Agent", "WhySignage-TrainFIDS/2.39")
	resp, err := s.getTrainHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("custom_feed HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	rows, err := parseGenericTrainJSON(body, b.ID, b.Direction)
	if err != nil {
		return nil, err
	}
	return finalizeTrainSnapshot("custom_feed", "Custom Open-Data / GTFS-RT-JSON Feed", rows), nil
}

func parseGenericTrainJSON(body []byte, boardID, defaultDir string) ([]db.TrainDepartureRow, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		var direct []db.TrainDepartureRow
		if err2 := json.Unmarshal(body, &direct); err2 == nil {
			for i := range direct {
				if direct[i].ID == "" {
					direct[i].ID = fmt.Sprintf("cf-%d", i)
				}
				direct[i].BoardID = boardID
				direct[i].Active = true
				if direct[i].Direction == "" {
					direct[i].Direction = defaultDir
				}
			}
			return direct, nil
		}
		return nil, err
	}
	for _, key := range []string{"departures", "trains", "items", "rows"} {
		if raw, ok := root[key]; ok {
			var list []db.TrainDepartureRow
			if err := json.Unmarshal(raw, &list); err == nil {
				for i := range list {
					if list[i].ID == "" {
						list[i].ID = fmt.Sprintf("cf-%d", i)
					}
					list[i].BoardID = boardID
					list[i].Active = true
					if list[i].Direction == "" {
						list[i].Direction = defaultDir
					}
				}
				return list, nil
			}
		}
	}
	// GTFS-RT JSON entity[] support
	if rawEnt, ok := root["entity"]; ok {
		var entities []struct {
			ID         string `json:"id"`
			TripUpdate *struct {
				Trip struct {
					TripID  string `json:"trip_id"`
					RouteID string `json:"route_id"`
				} `json:"trip"`
				StopTimeUpdate []struct {
					StopID    string `json:"stop_id"`
					Departure *struct {
						Delay int   `json:"delay"`
						Time  int64 `json:"time"`
					} `json:"departure"`
				} `json:"stop_time_update"`
			} `json:"trip_update"`
		}
		if err := json.Unmarshal(rawEnt, &entities); err == nil {
			rows := make([]db.TrainDepartureRow, 0, len(entities))
			for i, ent := range entities {
				if ent.TripUpdate == nil || len(ent.TripUpdate.StopTimeUpdate) == 0 {
					continue
				}
				stu := ent.TripUpdate.StopTimeUpdate[0]
				var depTime int64
				var delaySec int
				if stu.Departure != nil {
					depTime = stu.Departure.Time
					delaySec = stu.Departure.Delay
				}
				st := "ON TIME"
				if delaySec > 59 {
					st = "DELAYED"
				}
				rows = append(rows, db.TrainDepartureRow{
					ID:            fmt.Sprintf("gtfs-%d-%s", i, ent.ID),
					BoardID:       boardID,
					Direction:     "departures",
					TrainNumber:   ent.TripUpdate.Trip.TripID,
					TrainCategory: strings.ToUpper(ent.TripUpdate.Trip.RouteID),
					Destination:   stu.StopID,
					ScheduledTime: formatTrainClock(depTime, "", time.UTC),
					EstimatedTime: formatTrainClock(depTime+int64(delaySec), "", time.UTC),
					Status:        st,
					DelayMinutes:  delaySec / 60,
					Active:        true,
				})
			}
			return rows, nil
		}
	}
	return []db.TrainDepartureRow{}, nil
}

func mergeTrainRows(snap *db.TrainSnapshot, manual []db.TrainDepartureRow, dir string, maxRows int) []db.TrainDepartureRow {
	combined := make([]db.TrainDepartureRow, 0, maxRows)
	for _, r := range manual {
		if !r.Active {
			continue
		}
		if dir != "both" && r.Direction != dir {
			continue
		}
		combined = append(combined, r)
	}
	if snap != nil {
		for _, r := range snap.Departures {
			if dir != "both" && r.Direction != "" && r.Direction != dir {
				continue
			}
			combined = append(combined, r)
		}
	}
	sort.SliceStable(combined, func(i, j int) bool {
		if combined[i].Manual != combined[j].Manual {
			return combined[i].Manual
		}
		return combined[i].ScheduledTime < combined[j].ScheduledTime
	})
	if maxRows > 0 && len(combined) > maxRows {
		combined = combined[:maxRows]
	}
	return combined
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
