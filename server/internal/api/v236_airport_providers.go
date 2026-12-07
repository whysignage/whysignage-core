package api

import (
	"context"
	"encoding/json"
	"encoding/xml"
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
)

type AirportDirectoryEntry struct {
	IATA     string `json:"iata"`
	ICAO     string `json:"icao"`
	Name     string `json:"name"`
	City     string `json:"city"`
	Country  string `json:"country"`
	Timezone string `json:"timezone"`
	Avinor   bool   `json:"avinor_free,omitempty"`
}

var curatedAirportDirectory = []AirportDirectoryEntry{
	// Italy & Southern Europe
	{IATA: "MXP", ICAO: "LIMC", Name: "Milan Malpensa Airport", City: "Milan", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "LIN", ICAO: "LIML", Name: "Milan Linate Airport", City: "Milan", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "BGY", ICAO: "LIME", Name: "Milan Bergamo Orio al Serio", City: "Bergamo", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "FCO", ICAO: "LIRF", Name: "Rome Fiumicino Leonardo da Vinci", City: "Rome", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "CIA", ICAO: "LIRA", Name: "Rome Ciampino Airport", City: "Rome", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "VCE", ICAO: "LIPZ", Name: "Venice Marco Polo Airport", City: "Venice", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "TSF", ICAO: "LIPH", Name: "Treviso Antonio Canova Airport", City: "Treviso", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "BLQ", ICAO: "LIPE", Name: "Bologna Guglielmo Marconi", City: "Bologna", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "NAP", ICAO: "LIRN", Name: "Naples International Airport", City: "Naples", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "TRN", ICAO: "LIMF", Name: "Turin Caselle Airport", City: "Turin", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "FLR", ICAO: "LIRQ", Name: "Florence Amerigo Vespucci", City: "Florence", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "PSA", ICAO: "LIRP", Name: "Pisa Galileo Galilei", City: "Pisa", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "VRN", ICAO: "LIPX", Name: "Verona Villafranca Airport", City: "Verona", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "CTA", ICAO: "LICC", Name: "Catania Fontanarossa Airport", City: "Catania", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "PMO", ICAO: "LICJ", Name: "Palermo Falcone Borsellino", City: "Palermo", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "BRI", ICAO: "LIBD", Name: "Bari Karol Wojtyła Airport", City: "Bari", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "CAG", ICAO: "LIEE", Name: "Cagliari Elmas Airport", City: "Cagliari", Country: "IT", Timezone: "Europe/Rome"},
	{IATA: "OLB", ICAO: "LIEO", Name: "Olbia Costa Smeralda Airport", City: "Olbia", Country: "IT", Timezone: "Europe/Rome"},
	// Norway (Avinor free commercial XML)
	{IATA: "OSL", ICAO: "ENGM", Name: "Oslo Gardermoen Airport", City: "Oslo", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	{IATA: "BGO", ICAO: "ENBR", Name: "Bergen Flesland Airport", City: "Bergen", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	{IATA: "TRD", ICAO: "ENVA", Name: "Trondheim Værnes Airport", City: "Trondheim", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	{IATA: "SVG", ICAO: "ENZV", Name: "Stavanger Sola Airport", City: "Stavanger", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	{IATA: "TOS", ICAO: "ENTC", Name: "Tromsø Langnes Airport", City: "Tromsø", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	{IATA: "BOO", ICAO: "ENBO", Name: "Bodø Airport", City: "Bodø", Country: "NO", Timezone: "Europe/Oslo", Avinor: true},
	// Western & Central Europe
	{IATA: "LHR", ICAO: "EGLL", Name: "London Heathrow Airport", City: "London", Country: "GB", Timezone: "Europe/London"},
	{IATA: "LGW", ICAO: "EGKK", Name: "London Gatwick Airport", City: "London", Country: "GB", Timezone: "Europe/London"},
	{IATA: "STN", ICAO: "EGSS", Name: "London Stansted Airport", City: "London", Country: "GB", Timezone: "Europe/London"},
	{IATA: "MAN", ICAO: "EGCC", Name: "Manchester Airport", City: "Manchester", Country: "GB", Timezone: "Europe/London"},
	{IATA: "EDI", ICAO: "EGPH", Name: "Edinburgh Airport", City: "Edinburgh", Country: "GB", Timezone: "Europe/London"},
	{IATA: "DUB", ICAO: "EIDW", Name: "Dublin Airport", City: "Dublin", Country: "IE", Timezone: "Europe/Dublin"},
	{IATA: "CDG", ICAO: "LFPG", Name: "Paris Charles de Gaulle", City: "Paris", Country: "FR", Timezone: "Europe/Paris"},
	{IATA: "ORY", ICAO: "LFPO", Name: "Paris Orly Airport", City: "Paris", Country: "FR", Timezone: "Europe/Paris"},
	{IATA: "NCE", ICAO: "LFMN", Name: "Nice Côte d'Azur Airport", City: "Nice", Country: "FR", Timezone: "Europe/Paris"},
	{IATA: "LYS", ICAO: "LFLL", Name: "Lyon Saint-Exupéry", City: "Lyon", Country: "FR", Timezone: "Europe/Paris"},
	{IATA: "AMS", ICAO: "EHAM", Name: "Amsterdam Schiphol Airport", City: "Amsterdam", Country: "NL", Timezone: "Europe/Amsterdam"},
	{IATA: "BRU", ICAO: "EBBR", Name: "Brussels Airport", City: "Brussels", Country: "BE", Timezone: "Europe/Brussels"},
	{IATA: "FRA", ICAO: "EDDF", Name: "Frankfurt am Main Airport", City: "Frankfurt", Country: "DE", Timezone: "Europe/Berlin"},
	{IATA: "MUC", ICAO: "EDDM", Name: "Munich Franz Josef Strauss", City: "Munich", Country: "DE", Timezone: "Europe/Berlin"},
	{IATA: "BER", ICAO: "EDDB", Name: "Berlin Brandenburg Airport", City: "Berlin", Country: "DE", Timezone: "Europe/Berlin"},
	{IATA: "DUS", ICAO: "EDDL", Name: "Düsseldorf Airport", City: "Düsseldorf", Country: "DE", Timezone: "Europe/Berlin"},
	{IATA: "HAM", ICAO: "EDDH", Name: "Hamburg Airport", City: "Hamburg", Country: "DE", Timezone: "Europe/Berlin"},
	{IATA: "ZRH", ICAO: "LSZH", Name: "Zurich Airport", City: "Zurich", Country: "CH", Timezone: "Europe/Zurich"},
	{IATA: "GVA", ICAO: "LSGG", Name: "Geneva Cointrin Airport", City: "Geneva", Country: "CH", Timezone: "Europe/Zurich"},
	{IATA: "VIE", ICAO: "LOWW", Name: "Vienna International Airport", City: "Vienna", Country: "AT", Timezone: "Europe/Vienna"},
	{IATA: "MAD", ICAO: "LEMD", Name: "Madrid Barajas Adolfo Suárez", City: "Madrid", Country: "ES", Timezone: "Europe/Madrid"},
	{IATA: "BCN", ICAO: "LEBL", Name: "Barcelona El Prat Airport", City: "Barcelona", Country: "ES", Timezone: "Europe/Madrid"},
	{IATA: "PMI", ICAO: "LEPA", Name: "Palma de Mallorca Airport", City: "Palma", Country: "ES", Timezone: "Europe/Madrid"},
	{IATA: "AGP", ICAO: "LEMG", Name: "Málaga Costa del Sol", City: "Málaga", Country: "ES", Timezone: "Europe/Madrid"},
	{IATA: "LIS", ICAO: "LPPT", Name: "Lisbon Humberto Delgado", City: "Lisbon", Country: "PT", Timezone: "Europe/Lisbon"},
	{IATA: "OPO", ICAO: "LPPR", Name: "Porto Francisco Sá Carneiro", City: "Porto", Country: "PT", Timezone: "Europe/Lisbon"},
	{IATA: "ATH", ICAO: "LGAV", Name: "Athens Eleftherios Venizelos", City: "Athens", Country: "GR", Timezone: "Europe/Athens"},
	{IATA: "CPH", ICAO: "EKCH", Name: "Copenhagen Kastrup Airport", City: "Copenhagen", Country: "DK", Timezone: "Europe/Copenhagen"},
	{IATA: "ARN", ICAO: "ESSA", Name: "Stockholm Arlanda Airport", City: "Stockholm", Country: "SE", Timezone: "Europe/Stockholm"},
	{IATA: "HEL", ICAO: "EFHK", Name: "Helsinki Vantaa Airport", City: "Helsinki", Country: "FI", Timezone: "Europe/Helsinki"},
	{IATA: "WAW", ICAO: "EPWA", Name: "Warsaw Chopin Airport", City: "Warsaw", Country: "PL", Timezone: "Europe/Warsaw"},
	{IATA: "KRK", ICAO: "EPKK", Name: "Kraków John Paul II Airport", City: "Kraków", Country: "PL", Timezone: "Europe/Warsaw"},
	{IATA: "PRG", ICAO: "LKPR", Name: "Prague Václav Havel Airport", City: "Prague", Country: "CZ", Timezone: "Europe/Prague"},
	{IATA: "BUD", ICAO: "LHBP", Name: "Budapest Ferenc Liszt", City: "Budapest", Country: "HU", Timezone: "Europe/Budapest"},
	{IATA: "IST", ICAO: "LTFM", Name: "Istanbul Airport", City: "Istanbul", Country: "TR", Timezone: "Europe/Istanbul"},
	// North & South America
	{IATA: "JFK", ICAO: "KJFK", Name: "New York John F. Kennedy", City: "New York", Country: "US", Timezone: "America/New_York"},
	{IATA: "EWR", ICAO: "KEWR", Name: "Newark Liberty International", City: "Newark", Country: "US", Timezone: "America/New_York"},
	{IATA: "LAX", ICAO: "KLAX", Name: "Los Angeles International", City: "Los Angeles", Country: "US", Timezone: "America/Los_Angeles"},
	{IATA: "ORD", ICAO: "KORD", Name: "Chicago O'Hare International", City: "Chicago", Country: "US", Timezone: "America/Chicago"},
	{IATA: "MIA", ICAO: "KMIA", Name: "Miami International Airport", City: "Miami", Country: "US", Timezone: "America/New_York"},
	{IATA: "ATL", ICAO: "KATL", Name: "Hartsfield-Jackson Atlanta", City: "Atlanta", Country: "US", Timezone: "America/New_York"},
	{IATA: "DFW", ICAO: "KDFW", Name: "Dallas Fort Worth Airport", City: "Dallas", Country: "US", Timezone: "America/Chicago"},
	{IATA: "SFO", ICAO: "KSFO", Name: "San Francisco International", City: "San Francisco", Country: "US", Timezone: "America/Los_Angeles"},
	{IATA: "BOS", ICAO: "KBOS", Name: "Boston Logan International", City: "Boston", Country: "US", Timezone: "America/New_York"},
	{IATA: "YYZ", ICAO: "CYYZ", Name: "Toronto Pearson International", City: "Toronto", Country: "CA", Timezone: "America/Toronto"},
	{IATA: "MEX", ICAO: "MMMX", Name: "Mexico City Benito Juárez", City: "Mexico City", Country: "MX", Timezone: "America/Mexico_City"},
	{IATA: "GRU", ICAO: "SBGR", Name: "São Paulo Guarulhos Airport", City: "São Paulo", Country: "BR", Timezone: "America/Sao_Paulo"},
	{IATA: "GIG", ICAO: "SBGL", Name: "Rio de Janeiro Galeão", City: "Rio de Janeiro", Country: "BR", Timezone: "America/Sao_Paulo"},
	{IATA: "EZE", ICAO: "SAEZ", Name: "Buenos Aires Ministro Pistarini", City: "Buenos Aires", Country: "AR", Timezone: "America/Argentina/Buenos_Aires"},
	// Middle East & Asia-Pacific
	{IATA: "DXB", ICAO: "OMDB", Name: "Dubai International Airport", City: "Dubai", Country: "AE", Timezone: "Asia/Dubai"},
	{IATA: "DOH", ICAO: "OTHH", Name: "Doha Hamad International", City: "Doha", Country: "QA", Timezone: "Asia/Qatar"},
	{IATA: "RUH", ICAO: "OERK", Name: "Riyadh King Khalid Airport", City: "Riyadh", Country: "SA", Timezone: "Asia/Riyadh"},
	{IATA: "TLV", ICAO: "LLBG", Name: "Tel Aviv Ben Gurion Airport", City: "Tel Aviv", Country: "IL", Timezone: "Asia/Jerusalem"},
	{IATA: "SIN", ICAO: "WSSS", Name: "Singapore Changi Airport", City: "Singapore", Country: "SG", Timezone: "Asia/Singapore"},
	{IATA: "HKG", ICAO: "VHHH", Name: "Hong Kong International Airport", City: "Hong Kong", Country: "HK", Timezone: "Asia/Hong_Kong"},
	{IATA: "HND", ICAO: "RJTT", Name: "Tokyo Haneda Airport", City: "Tokyo", Country: "JP", Timezone: "Asia/Tokyo"},
	{IATA: "NRT", ICAO: "RJAA", Name: "Tokyo Narita International", City: "Tokyo", Country: "JP", Timezone: "Asia/Tokyo"},
	{IATA: "ICN", ICAO: "RKSI", Name: "Seoul Incheon International", City: "Seoul", Country: "KR", Timezone: "Asia/Seoul"},
	{IATA: "PEK", ICAO: "ZBAA", Name: "Beijing Capital International", City: "Beijing", Country: "CN", Timezone: "Asia/Shanghai"},
	{IATA: "PVG", ICAO: "ZSPD", Name: "Shanghai Pudong International", City: "Shanghai", Country: "CN", Timezone: "Asia/Shanghai"},
	{IATA: "DEL", ICAO: "VIDP", Name: "New Delhi Indira Gandhi", City: "New Delhi", Country: "IN", Timezone: "Asia/Kolkata"},
	{IATA: "BOM", ICAO: "VABB", Name: "Mumbai Chhatrapati Shivaji", City: "Mumbai", Country: "IN", Timezone: "Asia/Kolkata"},
	{IATA: "BKK", ICAO: "VTBS", Name: "Bangkok Suvarnabhumi Airport", City: "Bangkok", Country: "TH", Timezone: "Asia/Bangkok"},
	{IATA: "SYD", ICAO: "YSSY", Name: "Sydney Kingsford Smith Airport", City: "Sydney", Country: "AU", Timezone: "Australia/Sydney"},
	{IATA: "MEL", ICAO: "YMML", Name: "Melbourne Tullamarine Airport", City: "Melbourne", Country: "AU", Timezone: "Australia/Melbourne"},
}

func SearchAirportDirectory(query string) []AirportDirectoryEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return curatedAirportDirectory
	}
	var out []AirportDirectoryEntry
	for _, a := range curatedAirportDirectory {
		if strings.Contains(strings.ToLower(a.IATA), q) ||
			strings.Contains(strings.ToLower(a.ICAO), q) ||
			strings.Contains(strings.ToLower(a.Name), q) ||
			strings.Contains(strings.ToLower(a.City), q) ||
			strings.Contains(strings.ToLower(a.Country), q) {
			out = append(out, a)
		}
	}
	return out
}

func (s *Server) SetAirportHTTPClient(cli *http.Client) {
	s.airportHTTP = cli
}

func (s *Server) airportHTTPClient() *http.Client {
	if s.airportHTTP != nil {
		return s.airportHTTP
	}
	return netguard.NewHTTPClient(10*time.Second, netguard.AllowPrivateURLs())
}

func (s *Server) airportFetchBytes(ctx context.Context, targetURL string, headers map[string]string, validate bool) ([]byte, error) {
	if validate {
		if err := netguard.ValidateURL(targetURL, netguard.AllowPrivateURLs()); err != nil {
			return nil, fmt.Errorf("airport endpoint blocked: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WhySignageAirportFIDS/2.36 (+https://whysignage.com)")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.airportHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("airport feed returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 6<<20))
}

func normalizeAirportStatus(raw string, delayMin int) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case strings.Contains(u, "CANCEL"):
		return "CANCELLED"
	case strings.Contains(u, "BOARD"):
		return "BOARDING"
	case strings.Contains(u, "LAND") || strings.Contains(u, "ARRIV"):
		return "LANDED"
	case strings.Contains(u, "DEPART") || strings.Contains(u, "AIRBORNE"):
		return "DEPARTED"
	case strings.Contains(u, "DELAY") || delayMin >= 10:
		return "DELAYED"
	default:
		return "ON TIME"
	}
}

func hhmmFromISO(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 5 && raw[2] == ':' {
		return raw
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.Format("15:04")
	}
	if idx := strings.IndexByte(raw, 'T'); idx >= 0 && len(raw) >= idx+6 {
		return raw[idx+1 : idx+6]
	}
	if idx := strings.IndexByte(raw, ' '); idx >= 0 && len(raw) >= idx+6 {
		return raw[idx+1 : idx+6]
	}
	return raw
}

func (s *Server) fetchAirportSnapshot(ctx context.Context, board *db.AirportBoard) (*db.AirportSnapshot, error) {
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	iata := strings.ToUpper(strings.TrimSpace(board.AirportIATA))
	customURL := strings.TrimSpace(board.CustomFeedURL)

	switch board.Provider {
	case "demo":
		return &db.AirportSnapshot{
			Provider:    "demo",
			Attribution: "WhySignage Simulator (" + iata + ")",
			FetchedAt:   nowStr,
			Flights:     demoSampleFlights(now),
		}, nil

	case "avinor":
		endpoint := fmt.Sprintf("https://asrv.avinor.no/XmlFeed/v1.0?TimeFrom=1&TimeTo=12&airport=%s", url.QueryEscape(iata))
		if customURL != "" {
			endpoint = customURL
		}
		raw, err := s.airportFetchBytes(ctx, endpoint, nil, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseAvinorXML(raw, nowStr)

	case "custom_feed":
		if customURL == "" {
			return nil, fmt.Errorf("custom_feed requires custom_feed_url")
		}
		raw, err := s.airportFetchBytes(ctx, customURL, nil, true)
		if err != nil {
			return nil, err
		}
		return parseCustomFeed(raw, nowStr)

	case "aerodatabox":
		if strings.TrimSpace(board.APIKey) == "" && customURL == "" {
			return nil, fmt.Errorf("aerodatabox requires an API key")
		}
		endpoint := fmt.Sprintf("https://aerodatabox.p.rapidapi.com/flights/airports/iata/%s?offsetMinutes=-60&durationMinutes=360&withLeg=true", url.PathEscape(iata))
		if customURL != "" {
			endpoint = customURL
		}
		raw, err := s.airportFetchBytes(ctx, endpoint, map[string]string{
			"X-RapidAPI-Key":  board.APIKey,
			"X-RapidAPI-Host": "aerodatabox.p.rapidapi.com",
		}, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseAeroDataBoxJSON(raw, nowStr)

	case "aviationstack":
		if strings.TrimSpace(board.APIKey) == "" && customURL == "" {
			return nil, fmt.Errorf("aviationstack requires an API key")
		}
		endpoint := fmt.Sprintf("https://api.aviationstack.com/v1/flights?access_key=%s&dep_iata=%s", url.QueryEscape(board.APIKey), url.PathEscape(iata))
		if customURL != "" {
			endpoint = customURL
		}
		raw, err := s.airportFetchBytes(ctx, endpoint, nil, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseAviationStackJSON(raw, iata, nowStr)

	case "flightaware":
		if strings.TrimSpace(board.APIKey) == "" && customURL == "" {
			return nil, fmt.Errorf("flightaware requires an API key")
		}
		code := iata
		if board.AirportICAO != "" {
			code = strings.ToUpper(board.AirportICAO)
		}
		endpoint := fmt.Sprintf("https://aeroapi.flightaware.com/aeroapi/airports/%s/flights", url.PathEscape(code))
		if customURL != "" {
			endpoint = customURL
		}
		raw, err := s.airportFetchBytes(ctx, endpoint, map[string]string{"x-apikey": board.APIKey}, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseFlightAwareJSON(raw, nowStr)

	case "airlabs":
		if strings.TrimSpace(board.APIKey) == "" && customURL == "" {
			return nil, fmt.Errorf("airlabs requires an API key")
		}
		endpoint := fmt.Sprintf("https://airlabs.co/api/v9/schedules?dep_iata=%s&api_key=%s", url.QueryEscape(iata), url.QueryEscape(board.APIKey))
		if customURL != "" {
			endpoint = customURL
		}
		raw, err := s.airportFetchBytes(ctx, endpoint, nil, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseAirLabsJSON(raw, nowStr)

	case "schiphol":
		if strings.TrimSpace(board.APIKey) == "" && customURL == "" {
			return nil, fmt.Errorf("schiphol requires app_id:app_key in api_key")
		}
		endpoint := "https://api.schiphol.nl/public-flights/flights?includedelays=true&page=0"
		if customURL != "" {
			endpoint = customURL
		}
		appID, appKey, _ := strings.Cut(board.APIKey, ":")
		raw, err := s.airportFetchBytes(ctx, endpoint, map[string]string{
			"app_id":          strings.TrimSpace(appID),
			"app_key":         strings.TrimSpace(appKey),
			"ResourceVersion": "v4",
			"Accept":          "application/json",
		}, customURL != "")
		if err != nil {
			return nil, err
		}
		return parseSchipholJSON(raw, nowStr)

	default:
		return &db.AirportSnapshot{
			Provider:    "demo",
			Attribution: "WhySignage Simulator (" + iata + ")",
			FetchedAt:   nowStr,
			Flights:     demoSampleFlights(now),
		}, nil
	}
}

func demoSampleFlights(now time.Time) []db.AirportFlight {
	type row struct {
		id, dir, num, air, city, code, term, gate, st string
		off, delay                                    int
	}
	rows := []row{
		{"demo-1", "departures", "AZ 604", "ITA Airways", "NEW YORK JFK", "JFK", "1", "B14", "BOARDING", 35, 0},
		{"demo-2", "departures", "LH 253", "Lufthansa", "FRANKFURT", "FRA", "1", "A08", "DELAYED", 55, 25},
		{"demo-3", "departures", "AF 1213", "Air France", "PARIS CDG", "CDG", "1", "A19", "ON TIME", 80, 0},
		{"demo-4", "departures", "BA 565", "British Airways", "LONDON LHR", "LHR", "1", "B04", "ON TIME", 110, 0},
		{"demo-5", "departures", "EK 206", "Emirates", "DUBAI DXB", "DXB", "1", "B22", "ON TIME", 145, 0},
		{"demo-6", "arrivals", "LX 1628", "Swiss", "ZURICH", "ZRH", "1", "A03", "LANDED", 20, 0},
		{"demo-7", "arrivals", "KL 1631", "KLM", "AMSTERDAM", "AMS", "1", "A11", "DELAYED", 48, 18},
		{"demo-8", "arrivals", "IB 3254", "Iberia", "MADRID", "MAD", "1", "A16", "ON TIME", 75, 0},
		{"demo-9", "arrivals", "FR 4192", "Ryanair", "BARCELONA", "BCN", "2", "D02", "ON TIME", 105, 0},
	}
	out := make([]db.AirportFlight, 0, len(rows))
	for _, r := range rows {
		sched := now.Add(time.Duration(r.off) * time.Minute)
		est := sched.Add(time.Duration(r.delay) * time.Minute)
		out = append(out, db.AirportFlight{
			ID:            r.id,
			Direction:     r.dir,
			FlightNumber:  r.num,
			Airline:       r.air,
			City:          r.city,
			AirportCode:   r.code,
			ScheduledTime: sched.Format("15:04"),
			EstimatedTime: est.Format("15:04"),
			Terminal:      r.term,
			Gate:          r.gate,
			Status:        r.st,
			DelayMinutes:  r.delay,
			Active:        true,
		})
	}
	return out
}

func parseAvinorXML(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	var feed struct {
		Flights struct {
			Items []struct {
				UniqueID   string `xml:"uniqueID,attr"`
				Airline    string `xml:"airline"`
				FlightID   string `xml:"flight_id"`
				ArrDep     string `xml:"arr_dep"`
				SchedTime  string `xml:"schedule_time"`
				Airport    string `xml:"airport"`
				Gate       string `xml:"gate"`
				Status     struct {
					Code string `xml:"code,attr"`
					Time string `xml:"time,attr"`
				} `xml:"status"`
			} `xml:"flight"`
		} `xml:"flights"`
	}
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, err
	}
	out := make([]db.AirportFlight, 0, len(feed.Flights.Items))
	for i, it := range feed.Flights.Items {
		dir := "departures"
		if strings.EqualFold(it.ArrDep, "A") {
			dir = "arrivals"
		}
		st := "ON TIME"
		switch strings.ToUpper(it.Status.Code) {
		case "A":
			st = "LANDED"
		case "D":
			st = "DEPARTED"
		case "C":
			st = "CANCELLED"
		case "E":
			st = "BOARDING"
		case "N":
			st = "DELAYED"
		}
		sched := hhmmFromISO(it.SchedTime)
		est := sched
		if it.Status.Time != "" {
			est = hhmmFromISO(it.Status.Time)
		}
		id := it.UniqueID
		if id == "" {
			id = fmt.Sprintf("avinor-%d", i+1)
		}
		out = append(out, db.AirportFlight{
			ID:            id,
			Direction:     dir,
			FlightNumber:  strings.TrimSpace(it.FlightID),
			Airline:       strings.TrimSpace(it.Airline),
			City:          strings.ToUpper(strings.TrimSpace(it.Airport)),
			AirportCode:   strings.ToUpper(strings.TrimSpace(it.Airport)),
			ScheduledTime: sched,
			EstimatedTime: est,
			Gate:          strings.TrimSpace(it.Gate),
			Status:        st,
			Active:        true,
		})
	}
	return &db.AirportSnapshot{
		Provider:    "avinor",
		Attribution: "Avinor Flydata (Free Open Data)",
		FetchedAt:   fetchedAt,
		Flights:     out,
	}, nil
}

func parseCustomFeed(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "<") {
		return parseAvinorXML(raw, fetchedAt)
	}
	var arr []db.AirportFlight
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		for i := range arr {
			arr[i].Active = true
			if arr[i].Status == "" {
				arr[i].Status = "ON TIME"
			}
		}
		return &db.AirportSnapshot{Provider: "custom_feed", Attribution: "Custom Airport Feed", FetchedAt: fetchedAt, Flights: arr}, nil
	}
	var wrapper struct {
		Flights []db.AirportFlight `json:"flights"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, err
	}
	for i := range wrapper.Flights {
		wrapper.Flights[i].Active = true
	}
	return &db.AirportSnapshot{Provider: "custom_feed", Attribution: "Custom Airport Feed", FetchedAt: fetchedAt, Flights: wrapper.Flights}, nil
}

func parseAeroDataBoxJSON(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	type adbLeg struct {
		Number  string `json:"number"`
		Status  string `json:"status"`
		Airline struct {
			Name string `json:"name"`
		} `json:"airline"`
		Movement struct {
			Airport struct {
				IATA string `json:"iata"`
				Name string `json:"name"`
			} `json:"airport"`
			ScheduledTime struct {
				Local string `json:"local"`
			} `json:"scheduledTime"`
			RevisedTime struct {
				Local string `json:"local"`
			} `json:"revisedTime"`
			Terminal string `json:"terminal"`
			Gate     string `json:"gate"`
		} `json:"movement"`
	}
	var doc struct {
		Departures []adbLeg `json:"departures"`
		Arrivals   []adbLeg `json:"arrivals"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var out []db.AirportFlight
	add := func(dir string, list []adbLeg) {
		for i, l := range list {
			sched := hhmmFromISO(l.Movement.ScheduledTime.Local)
			est := hhmmFromISO(l.Movement.RevisedTime.Local)
			if est == "" {
				est = sched
			}
			out = append(out, db.AirportFlight{
				ID:            fmt.Sprintf("adb-%s-%d", dir, i+1),
				Direction:     dir,
				FlightNumber:  l.Number,
				Airline:       l.Airline.Name,
				City:          strings.ToUpper(l.Movement.Airport.Name),
				AirportCode:   l.Movement.Airport.IATA,
				ScheduledTime: sched,
				EstimatedTime: est,
				Terminal:      l.Movement.Terminal,
				Gate:          l.Movement.Gate,
				Status:        normalizeAirportStatus(l.Status, 0),
				Active:        true,
			})
		}
	}
	add("departures", doc.Departures)
	add("arrivals", doc.Arrivals)
	return &db.AirportSnapshot{Provider: "aerodatabox", Attribution: "AeroDataBox (BYO Key)", FetchedAt: fetchedAt, Flights: out}, nil
}

func parseAviationStackJSON(raw []byte, iata, fetchedAt string) (*db.AirportSnapshot, error) {
	var doc struct {
		Data []struct {
			FlightStatus string `json:"flight_status"`
			Airline      struct {
				Name string `json:"name"`
			} `json:"airline"`
			Flight struct {
				IATA string `json:"iata"`
			} `json:"flight"`
			Departure struct {
				IATA      string `json:"iata"`
				Airport   string `json:"airport"`
				Terminal  string `json:"terminal"`
				Gate      string `json:"gate"`
				Delay     int    `json:"delay"`
				Scheduled string `json:"scheduled"`
				Estimated string `json:"estimated"`
			} `json:"departure"`
			Arrival struct {
				IATA      string `json:"iata"`
				Airport   string `json:"airport"`
				Terminal  string `json:"terminal"`
				Gate      string `json:"gate"`
				Delay     int    `json:"delay"`
				Scheduled string `json:"scheduled"`
				Estimated string `json:"estimated"`
			} `json:"arrival"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make([]db.AirportFlight, 0, len(doc.Data))
	for i, d := range doc.Data {
		dir := "departures"
		city := d.Arrival.Airport
		code := d.Arrival.IATA
		term := d.Departure.Terminal
		gate := d.Departure.Gate
		sched := hhmmFromISO(d.Departure.Scheduled)
		est := hhmmFromISO(d.Departure.Estimated)
		delay := d.Departure.Delay
		if strings.EqualFold(d.Arrival.IATA, iata) {
			dir = "arrivals"
			city = d.Departure.Airport
			code = d.Departure.IATA
			term = d.Arrival.Terminal
			gate = d.Arrival.Gate
			sched = hhmmFromISO(d.Arrival.Scheduled)
			est = hhmmFromISO(d.Arrival.Estimated)
			delay = d.Arrival.Delay
		}
		if est == "" {
			est = sched
		}
		out = append(out, db.AirportFlight{
			ID:            fmt.Sprintf("avst-%d", i+1),
			Direction:     dir,
			FlightNumber:  d.Flight.IATA,
			Airline:       d.Airline.Name,
			City:          strings.ToUpper(city),
			AirportCode:   code,
			ScheduledTime: sched,
			EstimatedTime: est,
			Terminal:      term,
			Gate:          gate,
			Status:        normalizeAirportStatus(d.FlightStatus, delay),
			DelayMinutes:  delay,
			Active:        true,
		})
	}
	return &db.AirportSnapshot{Provider: "aviationstack", Attribution: "AviationStack (BYO Key)", FetchedAt: fetchedAt, Flights: out}, nil
}

func parseFlightAwareJSON(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	type faFlight struct {
		Ident       string `json:"ident"`
		Operator    string `json:"operator"`
		Status      string `json:"status"`
		GateOrigin  string `json:"gate_origin"`
		TerminalOrg string `json:"terminal_origin"`
		SchedOut    string `json:"scheduled_out"`
		EstOut      string `json:"estimated_out"`
		Dest        struct {
			CodeIATA string `json:"code_iata"`
			City     string `json:"city"`
		} `json:"destination"`
	}
	var doc struct {
		Departures []faFlight `json:"departures"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make([]db.AirportFlight, 0, len(doc.Departures))
	for i, f := range doc.Departures {
		out = append(out, db.AirportFlight{
			ID:            fmt.Sprintf("fa-%d", i+1),
			Direction:     "departures",
			FlightNumber:  f.Ident,
			Airline:       f.Operator,
			City:          strings.ToUpper(f.Dest.City),
			AirportCode:   f.Dest.CodeIATA,
			ScheduledTime: hhmmFromISO(f.SchedOut),
			EstimatedTime: hhmmFromISO(f.EstOut),
			Terminal:      f.TerminalOrg,
			Gate:          f.GateOrigin,
			Status:        normalizeAirportStatus(f.Status, 0),
			Active:        true,
		})
	}
	return &db.AirportSnapshot{Provider: "flightaware", Attribution: "FlightAware AeroAPI (BYO Key)", FetchedAt: fetchedAt, Flights: out}, nil
}

func parseAirLabsJSON(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	var doc struct {
		Response []struct {
			FlightIATA string `json:"flight_iata"`
			Airline    string `json:"airline_iata"`
			ArrIATA    string `json:"arr_iata"`
			DepTime    string `json:"dep_time"`
			DepEst     string `json:"dep_estimated"`
			Gate       string `json:"dep_gate"`
			Terminal   string `json:"dep_terminal"`
			Status     string `json:"status"`
			Delayed    int    `json:"delayed"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make([]db.AirportFlight, 0, len(doc.Response))
	for i, r := range doc.Response {
		out = append(out, db.AirportFlight{
			ID:            fmt.Sprintf("al-%d", i+1),
			Direction:     "departures",
			FlightNumber:  r.FlightIATA,
			Airline:       r.Airline,
			City:          r.ArrIATA,
			AirportCode:   r.ArrIATA,
			ScheduledTime: hhmmFromISO(r.DepTime),
			EstimatedTime: hhmmFromISO(r.DepEst),
			Terminal:      r.Terminal,
			Gate:          r.Gate,
			Status:        normalizeAirportStatus(r.Status, r.Delayed),
			DelayMinutes:  r.Delayed,
			Active:        true,
		})
	}
	return &db.AirportSnapshot{Provider: "airlabs", Attribution: "AirLabs (BYO Key)", FetchedAt: fetchedAt, Flights: out}, nil
}

func parseSchipholJSON(raw []byte, fetchedAt string) (*db.AirportSnapshot, error) {
	var doc struct {
		Flights []struct {
			FlightName       string   `json:"flightName"`
			FlightDirection  string   `json:"flightDirection"`
			ScheduleTime     string   `json:"scheduleTime"`
			EstimatedLanding string   `json:"estimatedLandingTime"`
			Gate             string   `json:"gate"`
			Terminal         int      `json:"terminal"`
			Route            struct {
				Destinations []string `json:"destinations"`
			} `json:"route"`
			PublicFlightState struct {
				FlightStates []string `json:"flightStates"`
			} `json:"publicFlightState"`
		} `json:"flights"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make([]db.AirportFlight, 0, len(doc.Flights))
	for i, f := range doc.Flights {
		dir := "departures"
		if strings.EqualFold(f.FlightDirection, "A") {
			dir = "arrivals"
		}
		dest := ""
		if len(f.Route.Destinations) > 0 {
			dest = f.Route.Destinations[0]
		}
		st := "ON TIME"
		if len(f.PublicFlightState.FlightStates) > 0 {
			st = normalizeAirportStatus(strings.Join(f.PublicFlightState.FlightStates, ","), 0)
		}
		out = append(out, db.AirportFlight{
			ID:            fmt.Sprintf("ams-%d", i+1),
			Direction:     dir,
			FlightNumber:  f.FlightName,
			City:          dest,
			AirportCode:   dest,
			ScheduledTime: hhmmFromISO(f.ScheduleTime),
			EstimatedTime: hhmmFromISO(f.EstimatedLanding),
			Terminal:      strconv.Itoa(f.Terminal),
			Gate:          f.Gate,
			Status:        st,
			Active:        true,
		})
	}
	return &db.AirportSnapshot{Provider: "schiphol", Attribution: "Royal Schiphol Public Flights (BYO Key)", FetchedAt: fetchedAt, Flights: out}, nil
}

func mergeBoardFlights(snap *db.AirportSnapshot, manual []db.AirportFlight, dirFilter string, maxRows int) []db.AirportFlight {
	combined := make([]db.AirportFlight, 0, len(manual)+16)
	for _, m := range manual {
		if !m.Active {
			continue
		}
		if dirFilter != "both" && m.Direction != dirFilter {
			continue
		}
		combined = append(combined, m)
	}
	if snap != nil {
		for _, f := range snap.Flights {
			if dirFilter != "both" && f.Direction != dirFilter {
				continue
			}
			combined = append(combined, f)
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
