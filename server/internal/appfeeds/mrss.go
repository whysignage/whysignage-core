package appfeeds

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxMRSSBytes         = 2 << 20
	maxQuotesBytes       = 2 << 20
	maxXMLDepth          = 32
	maxXMLTokens         = 100000
	maxMRSSEntries       = 100
	maxCandidatesPerItem = 64
	maxQuoteRows         = 200
	maxURLLength         = 2048
	mrssMaxTitleRunes    = 256
	mrssMaxBodyRunes     = 256
	mrssMaxDateRunes     = 64
	maxCaptureBytes      = 4096

	minMediaSeconds     = 1
	maxMediaSeconds     = 3600
	defaultImageSeconds = 10
	defaultVideoSeconds = 30
	defaultAudioSeconds = 30
)

var (
	ErrInputTooLarge   = errors.New("appfeeds: input exceeds size limit")
	ErrXMLDepthLimit   = errors.New("appfeeds: xml nesting exceeds depth limit")
	ErrXMLTokenLimit   = errors.New("appfeeds: xml token count exceeds limit")
	ErrInvalidFeed     = errors.New("appfeeds: unsupported or malformed feed")
	ErrMissingPriceCol = errors.New("appfeeds: csv missing price column")
)

// MediaEntry represents a validated media item parsed from an RSS/MRSS feed.
type MediaEntry struct {
	Title   string
	URL     string
	MIME    string
	Seconds int
}

type boundedReader struct {
	r         io.Reader
	remaining int64
}

func newBoundedReader(r io.Reader, limit int64) *boundedReader {
	return &boundedReader{r: r, remaining: limit}
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		var extra [1]byte
		n, err := b.r.Read(extra[:])
		if n > 0 {
			return 0, ErrInputTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

type rawMediaCandidate struct {
	title       string
	rawURL      string
	rawType     string
	medium      string
	rawDuration string
}

type xmlCaptureTarget uint8

const (
	captureNone xmlCaptureTarget = iota
	captureItemTitle
	captureItemMediaTitle
	captureItemItunesDur
	captureGroupTitle
	captureContentTitle
)

// ParseMRSS parses RSS 2.0 enclosures and Media RSS media:content elements
// (including media:group containers) from r without making any network calls.
func ParseMRSS(r io.Reader) ([]MediaEntry, error) {
	if r == nil {
		return nil, errors.New("appfeeds: mrss reader is nil")
	}

	br := newBoundedReader(r, maxMRSSBytes)
	dec := xml.NewDecoder(br)
	dec.Strict = true

	var (
		entries         []MediaEntry
		seenIndex       = make(map[string]int)
		seenExplicitDur []bool

		depth    int
		tokens   int
		rootSeen bool

		inItem         bool
		itemDepth      int
		itemTitle      string
		itemMediaTitle string
		itemItunesDur  string
		itemCandidates []rawMediaCandidate

		inGroup         bool
		groupDepth      int
		groupTitle      string
		groupCandidates []rawMediaCandidate

		inContent    bool
		contentDepth int
		curContent   rawMediaCandidate

		captureTarget xmlCaptureTarget
		captureDepth  int
		captureBuf    strings.Builder
	)

	startCapture := func(target xmlCaptureTarget, d int) {
		captureTarget = target
		captureDepth = d
		captureBuf.Reset()
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if errors.Is(err, ErrInputTooLarge) {
				return nil, ErrInputTooLarge
			}
			return nil, err
		}

		tokens++
		if tokens > maxXMLTokens {
			return nil, ErrXMLTokenLimit
		}

		switch t := tok.(type) {
		case xml.Directive:
			if bytes.Contains(bytes.ToUpper(t), []byte("ENTITY")) {
				return nil, ErrInvalidFeed
			}

		case xml.StartElement:
			depth++
			if depth > maxXMLDepth {
				return nil, ErrXMLDepthLimit
			}

			if !rootSeen {
				rootSeen = true
				local := strings.ToLower(t.Name.Local)
				if local != "rss" && local != "feed" && local != "rdf" {
					return nil, ErrInvalidFeed
				}
				continue
			}

			if !inItem {
				if isFeedItemElement(t.Name) {
					inItem = true
					itemDepth = depth
					itemTitle = ""
					itemMediaTitle = ""
					itemItunesDur = ""
					itemCandidates = itemCandidates[:0]
				}
				continue
			}

			if depth == itemDepth+1 {
				switch {
				case t.Name.Space == "" && strings.EqualFold(t.Name.Local, "title"):
					startCapture(captureItemTitle, depth)
				case isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "title"):
					startCapture(captureItemMediaTitle, depth)
				case isItunesNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "duration"):
					startCapture(captureItemItunesDur, depth)
				case t.Name.Space == "" && strings.EqualFold(t.Name.Local, "enclosure"):
					if len(itemCandidates) < maxCandidatesPerItem {
						itemCandidates = append(itemCandidates, parseEnclosureAttrs(t.Attr))
					}
				case isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "group"):
					inGroup = true
					groupDepth = depth
					groupTitle = ""
					groupCandidates = groupCandidates[:0]
				case isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "content"):
					inContent = true
					contentDepth = depth
					curContent = parseMediaContentAttrs(t.Attr)
				}
			} else if inGroup && !inContent && depth == groupDepth+1 {
				switch {
				case isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "title"):
					startCapture(captureGroupTitle, depth)
				case isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "content"):
					inContent = true
					contentDepth = depth
					curContent = parseMediaContentAttrs(t.Attr)
				}
			} else if inContent && depth == contentDepth+1 {
				if isMRSSNamespace(t.Name.Space) && strings.EqualFold(t.Name.Local, "title") {
					startCapture(captureContentTitle, depth)
				}
			}

		case xml.CharData:
			if captureTarget != captureNone && depth == captureDepth {
				rem := maxCaptureBytes - captureBuf.Len()
				if rem > 0 {
					chunk := []byte(t)
					if len(chunk) > rem {
						chunk = chunk[:rem]
					}
					captureBuf.Write(chunk)
				}
			}

		case xml.EndElement:
			if captureTarget != captureNone && depth == captureDepth {
				rawText := captureBuf.String()
				cleanTitle := sanitizeFeedText(rawText, mrssMaxTitleRunes)
				switch captureTarget {
				case captureItemTitle:
					if itemTitle == "" {
						itemTitle = cleanTitle
					}
				case captureItemMediaTitle:
					if itemMediaTitle == "" {
						itemMediaTitle = cleanTitle
					}
				case captureItemItunesDur:
					if itemItunesDur == "" {
						itemItunesDur = strings.TrimSpace(rawText)
					}
				case captureGroupTitle:
					if groupTitle == "" {
						groupTitle = cleanTitle
					}
				case captureContentTitle:
					if curContent.title == "" {
						curContent.title = cleanTitle
					}
				}
				captureTarget = captureNone
				captureBuf.Reset()
			}

			if inContent && depth == contentDepth {
				inContent = false
				if inGroup {
					if len(groupCandidates) < maxCandidatesPerItem {
						groupCandidates = append(groupCandidates, curContent)
					}
				} else if len(itemCandidates) < maxCandidatesPerItem {
					itemCandidates = append(itemCandidates, curContent)
				}
				curContent = rawMediaCandidate{}
			} else if inGroup && depth == groupDepth {
				inGroup = false
				for _, c := range groupCandidates {
					if c.title == "" {
						c.title = groupTitle
					}
					if len(itemCandidates) < maxCandidatesPerItem {
						itemCandidates = append(itemCandidates, c)
					}
				}
				groupCandidates = groupCandidates[:0]
				groupTitle = ""
			} else if inItem && depth == itemDepth {
				inItem = false
				fallbackTitle := itemMediaTitle
				if fallbackTitle == "" {
					fallbackTitle = itemTitle
				}
				for _, c := range itemCandidates {
					if c.title == "" {
						c.title = fallbackTitle
					}
					entry, hasExplicitDur, ok := buildMediaEntry(c, itemItunesDur)
					if !ok {
						continue
					}
					if idx, exists := seenIndex[entry.URL]; exists {
						if entries[idx].Title == "" && entry.Title != "" {
							entries[idx].Title = entry.Title
						}
						if !seenExplicitDur[idx] && hasExplicitDur {
							entries[idx].Seconds = entry.Seconds
							seenExplicitDur[idx] = true
						}
						continue
					}
					if len(entries) >= maxMRSSEntries {
						continue
					}
					seenIndex[entry.URL] = len(entries)
					seenExplicitDur = append(seenExplicitDur, hasExplicitDur)
					entries = append(entries, entry)
				}
				itemCandidates = itemCandidates[:0]
			}

			depth--
		}
	}

	if !rootSeen {
		return nil, ErrInvalidFeed
	}

	return entries, nil
}

func isFeedItemElement(name xml.Name) bool {
	if strings.EqualFold(name.Local, "item") {
		if name.Space == "" {
			return true
		}
		sp := strings.ToLower(name.Space)
		return strings.Contains(sp, "rss") || strings.Contains(sp, "purl.org/rss")
	}
	if strings.EqualFold(name.Local, "entry") {
		if name.Space == "" {
			return true
		}
		return strings.Contains(strings.ToLower(name.Space), "atom")
	}
	return false
}

func isMRSSNamespace(space string) bool {
	s := strings.ToLower(strings.TrimRight(strings.TrimSpace(space), "/"))
	return s == "media" ||
		s == "http://search.yahoo.com/mrss" ||
		s == "https://search.yahoo.com/mrss" ||
		s == "http://video.search.yahoo.com/mrss" ||
		s == "https://video.search.yahoo.com/mrss"
}

func isItunesNamespace(space string) bool {
	s := strings.ToLower(strings.TrimRight(strings.TrimSpace(space), "/"))
	return s == "itunes" ||
		s == "http://www.itunes.com/dtds/podcast-1.0.dtd" ||
		s == "https://www.itunes.com/dtds/podcast-1.0.dtd"
}

func parseEnclosureAttrs(attrs []xml.Attr) rawMediaCandidate {
	var c rawMediaCandidate
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch strings.ToLower(a.Name.Local) {
		case "url":
			c.rawURL = a.Value
		case "type":
			c.rawType = a.Value
		}
	}
	return c
}

func parseMediaContentAttrs(attrs []xml.Attr) rawMediaCandidate {
	var c rawMediaCandidate
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch strings.ToLower(a.Name.Local) {
		case "url":
			c.rawURL = a.Value
		case "type":
			c.rawType = a.Value
		case "medium":
			c.medium = a.Value
		case "duration":
			c.rawDuration = a.Value
		}
	}
	return c
}

func buildMediaEntry(c rawMediaCandidate, fallbackDur string) (MediaEntry, bool, bool) {
	normURL, parsedURL, ok := validateHTTPSURL(c.rawURL)
	if !ok {
		return MediaEntry{}, false, false
	}

	mimeType, ok := resolveMediaMIME(c.rawType, c.medium, parsedURL.Path)
	if !ok {
		return MediaEntry{}, false, false
	}

	secs, hasExplicit := parseDurationSeconds(c.rawDuration)
	if !hasExplicit {
		secs, hasExplicit = parseDurationSeconds(fallbackDur)
	}
	if !hasExplicit {
		secs = defaultDurationForMIME(mimeType)
	}

	return MediaEntry{
		Title:   sanitizeFeedText(c.title, mrssMaxTitleRunes),
		URL:     normURL,
		MIME:    mimeType,
		Seconds: secs,
	}, hasExplicit, true
}

func validateHTTPSURL(raw string) (string, *url.URL, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxURLLength {
		return "", nil, false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch <= 0x20 || ch == 0x7f || ch == '\\' {
			return "", nil, false
		}
	}

	u, err := url.Parse(s)
	if err != nil {
		return "", nil, false
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Opaque != "" {
		return "", nil, false
	}
	if u.User != nil {
		return "", nil, false
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", nil, false
	}

	host := u.Hostname()
	if host == "" {
		return "", nil, false
	}
	port := u.Port()
	if port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", nil, false
		}
	}

	normHost, ok := validatePublicHost(host)
	if !ok {
		return "", nil, false
	}

	u.Scheme = "https"
	if port != "" && port != "443" {
		u.Host = normHost + ":" + port
	} else {
		u.Host = normHost
	}
	u.Fragment = ""
	u.RawFragment = ""

	return u.String(), u, true
}

func validatePublicHost(host string) (string, bool) {
	if strings.ContainsAny(host, "%[]") {
		return "", false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "", false
	}

	norm := strings.ToLower(strings.TrimSuffix(host, "."))
	if norm == "" || len(norm) > 253 {
		return "", false
	}
	if _, err := netip.ParseAddr(norm); err == nil {
		return "", false
	}

	labels := strings.Split(norm, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, label := range labels {
		if !isValidDNSLabel(label) {
			return "", false
		}
	}

	tld := labels[len(labels)-1]
	if !isValidPublicTLD(tld) || isPrivateOrLocalTLD(tld) {
		return "", false
	}

	return norm, true
}

func isValidDNSLabel(label string) bool {
	if len(label) == 0 || len(label) > 63 {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func isValidPublicTLD(tld string) bool {
	if strings.HasPrefix(tld, "xn--") {
		return len(tld) >= 6
	}
	if len(tld) < 2 {
		return false
	}
	for i := 0; i < len(tld); i++ {
		if tld[i] < 'a' || tld[i] > 'z' {
			return false
		}
	}
	return true
}

func isPrivateOrLocalTLD(tld string) bool {
	switch tld {
	case "localhost", "local", "localdomain", "internal", "arpa",
		"lan", "home", "corp", "intranet", "private", "localnet", "invalid":
		return true
	default:
		return false
	}
}

func resolveMediaMIME(rawType, rawMedium, urlPath string) (string, bool) {
	medium := strings.ToLower(strings.TrimSpace(rawMedium))
	if medium != "" && medium != "image" && medium != "video" && medium != "audio" {
		return "", false
	}

	cleanType := normalizeMIMEType(rawType)
	if cleanType != "" && cleanType != "application/octet-stream" && cleanType != "binary/octet-stream" {
		if !isSupportedMediaMIME(cleanType) {
			return "", false
		}
		if medium != "" && !strings.HasPrefix(cleanType, medium+"/") {
			return "", false
		}
		return cleanType, true
	}

	inferred := inferMediaMIMEFromPath(urlPath)
	if inferred == "" {
		return "", false
	}
	if medium != "" && !strings.HasPrefix(inferred, medium+"/") {
		return "", false
	}
	return inferred, true
}

func normalizeMIMEType(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.IndexByte(s, ';'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.ToLower(s)
	if s == "image/jpg" {
		return "image/jpeg"
	}
	return s
}

func isSupportedMediaMIME(mimeType string) bool {
	kind, subtype, ok := strings.Cut(mimeType, "/")
	if !ok || subtype == "" || strings.ContainsRune(subtype, '/') {
		return false
	}
	if kind != "image" && kind != "video" && kind != "audio" {
		return false
	}
	if !((subtype[0] >= 'a' && subtype[0] <= 'z') || (subtype[0] >= '0' && subtype[0] <= '9')) {
		return false
	}
	for i := 0; i < len(subtype); i++ {
		c := subtype[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func inferMediaMIMEFromPath(urlPath string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(urlPath)))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".ogv":
		return "video/ogg"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".aac":
		return "audio/aac"
	case ".flac":
		return "audio/flac"
	default:
		return ""
	}
}

func parseDurationSeconds(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.ContainsRune(s, ':') {
		parts := strings.Split(s, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return 0, false
		}
		var total float64
		for i, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				return 0, false
			}
			var v float64
			var err error
			if i == len(parts)-1 {
				v, err = strconv.ParseFloat(part, 64)
			} else {
				var iv int
				iv, err = strconv.Atoi(part)
				v = float64(iv)
			}
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return 0, false
			}
			if i > 0 && v >= 60 {
				return 0, false
			}
			total = total*60 + v
		}
		return clampDuration(total)
	}

	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return clampDuration(v)
}

func clampDuration(v float64) (int, bool) {
	if v <= 0 {
		return 0, false
	}
	if v >= float64(maxMediaSeconds) {
		return maxMediaSeconds, true
	}
	secs := int(math.Round(v))
	if secs < minMediaSeconds {
		secs = minMediaSeconds
	}
	if secs > maxMediaSeconds {
		secs = maxMediaSeconds
	}
	return secs, true
}

func defaultDurationForMIME(mimeType string) int {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return defaultImageSeconds
	case strings.HasPrefix(mimeType, "video/"):
		return defaultVideoSeconds
	case strings.HasPrefix(mimeType, "audio/"):
		return defaultAudioSeconds
	default:
		return defaultImageSeconds
	}
}

func sanitizeFeedText(raw string, maxRunes int) string {
	s := strings.ToValidUTF8(raw, "")
	var b strings.Builder
	b.Grow(min(len(s), maxRunes*2))
	prevSpace := true
	count := 0
	for _, r := range s {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			if !prevSpace && count < maxRunes {
				b.WriteByte(' ')
				prevSpace = true
				count++
			}
			continue
		}
		if unicode.IsSpace(r) {
			if !prevSpace && count < maxRunes {
				b.WriteByte(' ')
				prevSpace = true
				count++
			}
			continue
		}
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		prevSpace = false
		count++
	}
	return strings.TrimSpace(b.String())
}

type quoteColumns struct {
	symbol    int
	name      int
	price     int
	currency  int
	change    int
	changePct int
	date      int
}

// ParseQuotes parses uploaded CSV price data into Row items without external
// data feeds or network calls.
func ParseQuotes(r io.Reader) ([]Row, error) {
	if r == nil {
		return nil, errors.New("appfeeds: quotes reader is nil")
	}

	br := bufio.NewReader(newBoundedReader(r, maxQuotesBytes))
	peeked, err := br.Peek(4096)
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(err, ErrInputTooLarge) {
			return nil, ErrInputTooLarge
		}
		return nil, err
	}
	if bytes.HasPrefix(peeked, []byte{0xEF, 0xBB, 0xBF}) {
		if _, derr := br.Discard(3); derr != nil {
			return nil, derr
		}
		peeked = peeked[3:]
	}

	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	cr.Comma = detectCSVDelimiter(peeked)

	var (
		rows        []Row
		headerKnown bool
		hasHeader   bool
		cols        quoteColumns
	)

	for {
		rec, err := cr.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if errors.Is(err, ErrInputTooLarge) {
				return nil, ErrInputTooLarge
			}
			return nil, err
		}
		if isBlankCSVRecord(rec) {
			continue
		}

		if !headerKnown {
			headerKnown = true
			detected, isHeader := parseQuoteHeader(rec)
			if isHeader {
				if detected.price < 0 {
					return nil, ErrMissingPriceCol
				}
				hasHeader = true
				cols = detected
				continue
			}
		}

		if len(rows) >= maxQuoteRows {
			continue
		}

		var row Row
		var ok bool
		if hasHeader {
			row, ok = parseHeaderedQuoteRow(rec, cols)
		} else {
			row, ok = parseHeaderlessQuoteRow(rec)
		}
		if ok {
			rows = append(rows, row)
		}
	}

	return rows, nil
}

func detectCSVDelimiter(sample []byte) rune {
	inQuotes := false
	hasComma := false
	hasSemicolon := false
	for _, ch := range sample {
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if inQuotes {
			continue
		}
		if ch == '\n' || ch == '\r' {
			if hasComma || hasSemicolon {
				break
			}
			continue
		}
		if ch == ',' {
			hasComma = true
		} else if ch == ';' {
			hasSemicolon = true
		}
	}
	if !hasComma && hasSemicolon {
		return ';'
	}
	return ','
}

func isBlankCSVRecord(rec []string) bool {
	for _, f := range rec {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

func normalizeHeaderKey(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	return s
}

func parseQuoteHeader(rec []string) (quoteColumns, bool) {
	cols := quoteColumns{
		symbol:    -1,
		name:      -1,
		price:     -1,
		currency:  -1,
		change:    -1,
		changePct: -1,
		date:      -1,
	}
	matched := 0
	for i, raw := range rec {
		switch normalizeHeaderKey(raw) {
		case "symbol", "ticker", "code", "isin":
			if cols.symbol < 0 {
				cols.symbol = i
			}
			matched++
		case "name", "title", "asset", "instrument", "security", "item", "product", "label", "description":
			if cols.name < 0 {
				cols.name = i
			}
			matched++
		case "price", "last", "close", "value", "rate", "quote", "amount", "last_price", "unit_price":
			if cols.price < 0 {
				cols.price = i
			}
			matched++
		case "currency", "ccy", "curr", "unit":
			if cols.currency < 0 {
				cols.currency = i
			}
			matched++
		case "change", "chg", "delta", "diff":
			if cols.change < 0 {
				cols.change = i
			}
			matched++
		case "changepct", "change_pct", "change%", "chg_pct", "chg%", "pct", "percent", "change_percent", "pct_change":
			if cols.changePct < 0 {
				cols.changePct = i
			}
			matched++
		case "date", "time", "timestamp", "updated", "updated_at", "as_of", "asof", "trade_date":
			if cols.date < 0 {
				cols.date = i
			}
			matched++
		}
	}

	if cols.price >= 0 || matched >= 2 {
		return cols, true
	}
	if matched == 1 {
		if len(rec) >= 2 {
			if _, _, ok := parsePrice(rec[1]); ok {
				return cols, false
			}
		}
		return cols, true
	}
	return cols, false
}

func csvField(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return rec[idx]
}

func parseHeaderedQuoteRow(rec []string, cols quoteColumns) (Row, bool) {
	price, priceSym, ok := parsePrice(csvField(rec, cols.price))
	if !ok {
		return Row{}, false
	}

	sym := sanitizeFeedText(csvField(rec, cols.symbol), mrssMaxTitleRunes)
	name := sanitizeFeedText(csvField(rec, cols.name), mrssMaxTitleRunes)
	if cols.symbol >= 0 && sym == "" {
		return Row{}, false
	}
	var title string
	switch {
	case sym != "" && name != "" && !strings.EqualFold(sym, name):
		title = sanitizeFeedText(sym+" - "+name, mrssMaxTitleRunes)
	case sym != "":
		title = sym
	default:
		title = name
	}
	if title == "" {
		return Row{}, false
	}

	body := formatQuoteBody(
		price,
		priceSym,
		csvField(rec, cols.currency),
		csvField(rec, cols.change),
		csvField(rec, cols.changePct),
	)
	date := sanitizeFeedText(csvField(rec, cols.date), mrssMaxDateRunes)

	return Row{
		Title: title,
		Body:  body,
		Date:  date,
	}, true
}

func parseHeaderlessQuoteRow(rec []string) (Row, bool) {
	if len(rec) < 2 {
		return Row{}, false
	}
	title := sanitizeFeedText(rec[0], mrssMaxTitleRunes)
	if title == "" {
		return Row{}, false
	}
	price, priceSym, ok := parsePrice(rec[1])
	if !ok {
		return Row{}, false
	}

	var currency, change, date string
	for _, raw := range rec[2:] {
		cell := strings.TrimSpace(raw)
		if cell == "" {
			continue
		}
		if currency == "" && isCurrencyCode(cell) {
			currency = cell
		} else if change == "" && looksLikeChange(cell) {
			change = cell
		} else if date == "" {
			date = sanitizeFeedText(cell, mrssMaxDateRunes)
		}
	}

	return Row{
		Title: title,
		Body:  formatQuoteBody(price, priceSym, currency, change, ""),
		Date:  date,
	}, true
}

func parsePrice(raw string) (float64, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", false
	}
	var symbol string
	switch {
	case strings.HasPrefix(s, "$"):
		symbol = "$"
		s = strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, "€"):
		symbol = "€"
		s = strings.TrimSpace(strings.TrimPrefix(s, "€"))
	case strings.HasPrefix(s, "£"):
		symbol = "£"
		s = strings.TrimSpace(strings.TrimPrefix(s, "£"))
	case strings.HasPrefix(s, "¥"):
		symbol = "¥"
		s = strings.TrimSpace(strings.TrimPrefix(s, "¥"))
	}
	if s == "" {
		return 0, "", false
	}

	cleaned := normalizeDecimalString(s)
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, "", false
	}
	return v, symbol, true
}

func normalizeDecimalString(s string) string {
	s = strings.ReplaceAll(s, " ", "")
	lastComma := strings.LastIndexByte(s, ',')
	lastDot := strings.LastIndexByte(s, '.')
	switch {
	case lastComma >= 0 && lastDot >= 0:
		if lastDot > lastComma {
			return strings.ReplaceAll(s, ",", "")
		}
		s = strings.ReplaceAll(s, ".", "")
		return strings.ReplaceAll(s, ",", ".")
	case lastComma >= 0:
		if strings.Count(s, ",") == 1 {
			frac := s[lastComma+1:]
			if len(frac) != 3 {
				return strings.Replace(s, ",", ".", 1)
			}
		}
		return strings.ReplaceAll(s, ",", "")
	default:
		return s
	}
}

func formatPrice(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	dot := strings.IndexByte(s, '.')
	if dot < 0 {
		return s
	}
	end := len(s)
	for end > dot+3 && s[end-1] == '0' {
		end--
	}
	return s[:end]
}

func formatQuoteBody(price float64, priceSym, currency, change, changePct string) string {
	priceText := formatPrice(price)
	curr := sanitizeFeedText(currency, 16)

	var b strings.Builder
	switch {
	case curr != "":
		b.WriteString(priceText)
		b.WriteByte(' ')
		b.WriteString(curr)
	case priceSym != "":
		b.WriteString(priceSym)
		b.WriteString(priceText)
	default:
		b.WriteString(priceText)
	}

	chg := sanitizeFeedText(change, 32)
	pct := sanitizeFeedText(changePct, 32)
	if pct != "" && !strings.HasSuffix(pct, "%") {
		pct += "%"
	}
	switch {
	case chg != "" && pct != "":
		b.WriteString(" (")
		b.WriteString(chg)
		b.WriteString(", ")
		b.WriteString(pct)
		b.WriteByte(')')
	case chg != "":
		b.WriteString(" (")
		b.WriteString(chg)
		b.WriteByte(')')
	case pct != "":
		b.WriteString(" (")
		b.WriteString(pct)
		b.WriteByte(')')
	}

	return sanitizeFeedText(b.String(), mrssMaxBodyRunes)
}

func isCurrencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

func looksLikeChange(s string) bool {
	if strings.HasSuffix(s, "%") {
		num := strings.TrimSpace(strings.TrimSuffix(s, "%"))
		if num == "" {
			return false
		}
		v, err := strconv.ParseFloat(normalizeDecimalString(num), 64)
		return err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		v, err := strconv.ParseFloat(normalizeDecimalString(s), 64)
		return err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	return false
}

var _ = utf8.RuneCountInString
