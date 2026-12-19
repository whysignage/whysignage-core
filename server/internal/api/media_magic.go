package api

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const (
	mediaMagicHeaderBytes = 4096
	maxSafeSVGBytes       = 16 << 20
	maxOfficeZipScanBytes = 64 << 20
)

var (
	pngMagic  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	ebmlMagic = []byte{0x1A, 0x45, 0xDF, 0xA3}
	zipMagic  = []byte{'P', 'K', 0x03, 0x04}
	ole2Magic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
)

var allowedMediaExtensions = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".wav":  "audio/wav",
	".mp3":  "audio/mpeg",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".opus": "audio/opus",
	".flac": "audio/flac",
	".m4a":  "audio/mp4",
	".pdf":  "application/pdf",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
	".ppt":  "application/vnd.ms-powerpoint",
	".doc":  "application/msword",
}

// ValidateMediaStream validates that filename uses an allowed signage media extension
// and that the binary header (magic bytes / container signature) of rs matches that exact format.
// It always rewinds rs back to offset 0 before returning.
func ValidateMediaStream(filename string, rs io.ReadSeeker, totalSize int64) (string, error) {
	if rs == nil {
		return "", errors.New("media stream mancante")
	}
	defer func() {
		_, _ = rs.Seek(0, io.SeekStart)
	}()

	cleanName := strings.TrimSpace(filename)
	if cleanName == "" || hasControlChar(cleanName) {
		return "", errors.New("nome file non valido")
	}
	ext := strings.ToLower(filepath.Ext(cleanName))
	canonicalMime, allowed := allowedMediaExtensions[ext]
	if !allowed {
		if ext == "" {
			return "", errors.New("formato file non supportato: estensione mancante")
		}
		return "", fmt.Errorf("formato file non supportato: estensione %s non consentita", ext)
	}

	endPos, err := rs.Seek(0, io.SeekEnd)
	if err != nil {
		return "", fmt.Errorf("impossibile determinare la dimensione del file: %w", err)
	}
	size := endPos
	if size <= 0 && totalSize > 0 {
		size = totalSize
	}
	if size <= 0 {
		return "", errors.New("il file caricato è vuoto")
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("impossibile leggere l'intestazione del file: %w", err)
	}

	headBuf := make([]byte, mediaMagicHeaderBytes)
	n, err := io.ReadFull(rs, headBuf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("impossibile leggere i magic bytes del file: %w", err)
	}
	head := headBuf[:n]
	if len(head) == 0 {
		return "", errors.New("il file caricato è vuoto")
	}

	var matched bool
	switch ext {
	case ".png":
		matched = matchPNG(head)
	case ".jpg", ".jpeg":
		matched = matchJPEG(head)
	case ".gif":
		matched = matchGIF(head)
	case ".webp":
		matched = matchWEBP(head)
	case ".bmp":
		matched = matchBMP(head)
	case ".avif":
		matched = matchAVIF(head, size)
	case ".svg":
		if _, err := rs.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("impossibile rileggere il file SVG: %w", err)
		}
		if svgErr := validateSafeSVGStream(rs, size); svgErr != nil {
			return "", svgErr
		}
		matched = true
	case ".mp4", ".m4v", ".mov":
		matched = matchISOBMFFVideo(head, size)
	case ".webm":
		matched = matchWebM(head)
	case ".mkv":
		matched = matchMKV(head)
	case ".wav":
		matched = matchWAV(head)
	case ".mp3":
		matched = matchMP3(head)
	case ".aac":
		matched = matchAAC(head)
	case ".ogg":
		matched = matchOGG(head)
	case ".opus":
		matched = matchOPUS(head)
	case ".flac":
		matched = matchFLAC(head)
	case ".m4a":
		matched = matchM4A(head, size)
	case ".pdf":
		matched = matchPDF(head)
	case ".pptx", ".docx", ".xlsx", ".odp":
		if !matchZipHeader(head) {
			return "", fmt.Errorf("contenuto del file non valido: l'intestazione binaria (magic bytes) non corrisponde all'estensione %s", ext)
		}
		if officeErr := validateOfficeZipContainer(rs, size, ext); officeErr != nil {
			return "", officeErr
		}
		matched = true
	case ".ppt", ".doc":
		matched = matchOLE2(head)
	}

	if !matched {
		return "", fmt.Errorf("contenuto del file non valido: l'intestazione binaria (magic bytes) non corrisponde all'estensione %s", ext)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("impossibile riposizionare lo stream del file: %w", err)
	}
	return canonicalMime, nil
}

// ValidateMediaBytes validates an in-memory media payload by extension and magic bytes.
func ValidateMediaBytes(filename string, data []byte) (string, error) {
	return ValidateMediaStream(filename, bytes.NewReader(data), int64(len(data)))
}

// ValidateZipMagicBytes verifies a .zip filename (when supplied) and exact PK\x03\x04 magic bytes at offset 0.
func ValidateZipMagicBytes(filename string, data []byte) error {
	clean := strings.TrimSpace(filename)
	if clean != "" {
		if hasControlChar(clean) {
			return errors.New("nome file ZIP non valido")
		}
		if !strings.EqualFold(filepath.Ext(clean), ".zip") {
			return errors.New("formato archivio non supportato: è richiesto un file .zip")
		}
	}
	if !matchZipHeader(data) {
		return errors.New("archivio ZIP non valido: intestazione binaria (magic bytes PK) mancante all'inizio del file")
	}
	return nil
}

// ValidateRasterOrSVGImageBytes verifies image bytes by magic bytes (or safe SVG XML)
// and enforces agreement with declaredMime when provided.
func ValidateRasterOrSVGImageBytes(data []byte, declaredMime string) (string, error) {
	if len(data) == 0 {
		return "", errors.New("immagine vuota")
	}
	size := int64(len(data))
	head := data
	if len(head) > mediaMagicHeaderBytes {
		head = head[:mediaMagicHeaderBytes]
	}

	detected := ""
	switch {
	case matchPNG(head):
		detected = "image/png"
	case matchJPEG(head):
		detected = "image/jpeg"
	case matchGIF(head):
		detected = "image/gif"
	case matchWEBP(head):
		detected = "image/webp"
	case matchBMP(head):
		detected = "image/bmp"
	case matchAVIF(head, size):
		detected = "image/avif"
	default:
		if err := validateSafeSVGStream(bytes.NewReader(data), size); err == nil {
			detected = "image/svg+xml"
		}
	}
	if detected == "" {
		return "", errors.New("contenuto immagine non valido: intestazione binaria (magic bytes) non riconosciuta")
	}

	normDeclared := normalizeDeclaredImageMime(declaredMime)
	if normDeclared != "" && normDeclared != "application/octet-stream" && normDeclared != detected {
		return "", fmt.Errorf("tipo immagine dichiarato (%s) non coerente con l'intestazione reale (%s)", normDeclared, detected)
	}
	return detected, nil
}

func normalizeDeclaredImageMime(raw string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
	if ct == "image/jpg" {
		return "image/jpeg"
	}
	return ct
}

func hasControlChar(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func matchPNG(head []byte) bool {
	return len(head) >= len(pngMagic) && bytes.Equal(head[:len(pngMagic)], pngMagic)
}

func matchJPEG(head []byte) bool {
	return len(head) >= 4 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF
}

func matchGIF(head []byte) bool {
	return len(head) >= 10 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a")
}

func matchWEBP(head []byte) bool {
	return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP"
}

func matchBMP(head []byte) bool {
	return len(head) >= 14 && string(head[:2]) == "BM" &&
		head[6] == 0x00 && head[7] == 0x00 && head[8] == 0x00 && head[9] == 0x00
}

func matchZipHeader(head []byte) bool {
	return len(head) >= len(zipMagic) && bytes.Equal(head[:len(zipMagic)], zipMagic)
}

func matchOLE2(head []byte) bool {
	return len(head) >= len(ole2Magic) && bytes.Equal(head[:len(ole2Magic)], ole2Magic)
}

func matchPDF(head []byte) bool {
	return len(head) >= 5 && string(head[:5]) == "%PDF-"
}

func matchWAV(head []byte) bool {
	return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE"
}

func matchID3v2(head []byte) bool {
	return len(head) >= 10 &&
		head[0] == 'I' && head[1] == 'D' && head[2] == '3' &&
		head[3] < 0xFF && head[4] < 0xFF &&
		(head[6]&0x80) == 0 && (head[7]&0x80) == 0 && (head[8]&0x80) == 0 && (head[9]&0x80) == 0
}

func matchMPEGFrameSync(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	if head[0] != 0xFF || (head[1]&0xE0) != 0xE0 {
		return false
	}
	version := (head[1] >> 3) & 0x03
	layer := (head[1] >> 1) & 0x03
	bitrateIdx := (head[2] >> 4) & 0x0F
	sampleRateIdx := (head[2] >> 2) & 0x03
	return version != 0x01 && layer != 0x00 && bitrateIdx != 0x00 && bitrateIdx != 0x0F && sampleRateIdx != 0x03
}

func matchMP3(head []byte) bool {
	return matchID3v2(head) || matchMPEGFrameSync(head)
}

func matchAAC(head []byte) bool {
	if len(head) >= 4 && head[0] == 0xFF && (head[1]&0xF6) == 0xF0 {
		return true
	}
	if len(head) >= 4 && string(head[:4]) == "ADIF" {
		return true
	}
	return matchID3v2(head)
}

func matchOGG(head []byte) bool {
	return len(head) >= 14 && string(head[:4]) == "OggS" && head[4] == 0x00
}

func matchOPUS(head []byte) bool {
	if !matchOGG(head) {
		return false
	}
	if len(head) < 36 {
		return true
	}
	limit := len(head)
	if limit > 128 {
		limit = 128
	}
	return bytes.Contains(head[:limit], []byte("OpusHead"))
}

func matchFLAC(head []byte) bool {
	return (len(head) >= 4 && string(head[:4]) == "fLaC") || matchID3v2(head)
}

func matchMKV(head []byte) bool {
	return len(head) >= len(ebmlMagic) && bytes.Equal(head[:len(ebmlMagic)], ebmlMagic)
}

func matchWebM(head []byte) bool {
	if !matchMKV(head) {
		return false
	}
	limit := len(head)
	if limit > 128 {
		limit = 128
	}
	prefix := head[:limit]
	if bytes.Contains(prefix, []byte("matroska")) && !bytes.Contains(prefix, []byte("webm")) {
		return false
	}
	return true
}

func isPrintable4CC(b []byte) bool {
	if len(b) != 4 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7E {
			return false
		}
	}
	return true
}

func extractFTYPBrands(head []byte, totalSize int64) (major string, compat []string, ok bool) {
	if len(head) < 16 {
		return "", nil, false
	}
	boxType := string(head[4:8])
	if boxType != "ftyp" && boxType != "styp" {
		return "", nil, false
	}
	boxSize := uint64(binary.BigEndian.Uint32(head[0:4]))
	if boxSize < 16 || boxSize > 4096 || int64(boxSize) > totalSize {
		return "", nil, false
	}
	if !isPrintable4CC(head[8:12]) {
		return "", nil, false
	}
	major = string(head[8:12])
	end := int(boxSize)
	if end > len(head) {
		end = len(head)
	}
	for off := 16; off+4 <= end; off += 4 {
		if isPrintable4CC(head[off : off+4]) {
			compat = append(compat, string(head[off:off+4]))
		}
	}
	return major, compat, true
}

func matchAVIF(head []byte, totalSize int64) bool {
	major, compat, ok := extractFTYPBrands(head, totalSize)
	if !ok {
		return false
	}
	if major == "avif" || major == "avis" {
		return true
	}
	for _, b := range compat {
		if b == "avif" || b == "avis" {
			return true
		}
	}
	return false
}

func matchM4A(head []byte, totalSize int64) bool {
	major, _, ok := extractFTYPBrands(head, totalSize)
	if !ok {
		return false
	}
	switch major {
	case "avif", "avis", "heic", "heix":
		return false
	default:
		return true
	}
}

func matchISOBMFFVideo(head []byte, totalSize int64) bool {
	if len(head) < 16 {
		return false
	}
	boxSize := uint64(binary.BigEndian.Uint32(head[0:4]))
	boxType := string(head[4:8])

	switch boxType {
	case "ftyp", "styp":
		major, compat, ok := extractFTYPBrands(head, totalSize)
		if !ok {
			return false
		}
		switch major {
		case "avif", "avis", "heic", "heix", "mif1", "msf1", "M4A ", "M4B ":
			for _, b := range compat {
				if b == "mp41" || b == "mp42" || b == "isom" || b == "qt  " {
					return true
				}
			}
			return false
		default:
			return true
		}
	case "moov":
		if boxSize < 16 || int64(boxSize) > totalSize {
			return false
		}
		childSize := binary.BigEndian.Uint32(head[8:12])
		childType := string(head[12:16])
		if childSize < 8 {
			return false
		}
		switch childType {
		case "mvhd", "trak", "udta", "meta", "mvex", "cmov", "iods":
			return true
		default:
			return false
		}
	case "wide", "free", "skip":
		if boxSize < 8 || int(boxSize)+8 > len(head) {
			return false
		}
		nextType := string(head[boxSize+4 : boxSize+8])
		switch nextType {
		case "ftyp", "moov", "mdat", "wide", "free", "skip":
			return true
		default:
			return false
		}
	case "mdat":
		if boxSize == 1 {
			extSize := binary.BigEndian.Uint64(head[8:16])
			return extSize >= 16 && extSize <= uint64(totalSize)
		}
		return boxSize >= 16 && int64(boxSize) == totalSize
	default:
		return false
	}
}

func validateOfficeZipContainer(rs io.ReadSeeker, size int64, ext string) error {
	var (
		ra      io.ReaderAt
		zipSize = size
	)
	if readerAt, ok := rs.(io.ReaderAt); ok {
		ra = readerAt
	} else {
		if size > maxOfficeZipScanBytes {
			return fmt.Errorf("documento %s supera il limite di verifica archivio", ext)
		}
		if _, err := rs.Seek(0, io.SeekStart); err != nil {
			return err
		}
		buf, err := io.ReadAll(io.LimitReader(rs, maxOfficeZipScanBytes+1))
		if err != nil {
			return err
		}
		if int64(len(buf)) > maxOfficeZipScanBytes {
			return fmt.Errorf("documento %s supera il limite di verifica archivio", ext)
		}
		ra = bytes.NewReader(buf)
		zipSize = int64(len(buf))
	}

	zr, err := zip.NewReader(ra, zipSize)
	if err != nil {
		return fmt.Errorf("documento %s non valido: archivio ZIP corrotto", ext)
	}

	var hasContentTypes, hasPPT, hasWord, hasXL, hasODF bool
	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		lower := strings.ToLower(name)
		switch {
		case lower == "[content_types].xml":
			hasContentTypes = true
		case strings.HasPrefix(lower, "ppt/"):
			hasPPT = true
		case strings.HasPrefix(lower, "word/"):
			hasWord = true
		case strings.HasPrefix(lower, "xl/"):
			hasXL = true
		case lower == "content.xml" || lower == "meta-inf/manifest.xml":
			hasODF = true
		}
	}

	switch ext {
	case ".pptx":
		if !hasContentTypes || !hasPPT {
			return errors.New("contenuto del file non valido: l'archivio non è una presentazione PowerPoint (.pptx)")
		}
	case ".docx":
		if !hasContentTypes || !hasWord {
			return errors.New("contenuto del file non valido: l'archivio non è un documento Word (.docx)")
		}
	case ".xlsx":
		if !hasContentTypes || !hasXL {
			return errors.New("contenuto del file non valido: l'archivio non è un foglio Excel (.xlsx)")
		}
	case ".odp":
		if !hasODF {
			return errors.New("contenuto del file non valido: l'archivio non è una presentazione OpenDocument (.odp)")
		}
	}
	return nil
}

func validateSafeSVGStream(r io.Reader, size int64) error {
	if size <= 0 {
		return errors.New("file SVG vuoto")
	}
	if size > maxSafeSVGBytes {
		return errors.New("file SVG supera il limite massimo di 16 MiB")
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxSafeSVGBytes+1))
	if err != nil {
		return fmt.Errorf("errore lettura file SVG: %w", err)
	}
	if int64(len(raw)) > maxSafeSVGBytes {
		return errors.New("file SVG supera il limite massimo di 16 MiB")
	}

	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	lowerRaw := bytes.ToLower(raw)
	if bytes.Contains(lowerRaw, []byte("<!doctype")) || bytes.Contains(lowerRaw, []byte("<!entity")) {
		return errors.New("file SVG rifiutato: dichiarazioni DOCTYPE/ENTITY non consentite")
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	sawRoot := false
	for {
		tok, tErr := dec.Token()
		if errors.Is(tErr, io.EOF) {
			break
		}
		if tErr != nil {
			return errors.New("file SVG non valido: struttura XML malformata")
		}
		switch el := tok.(type) {
		case xml.Directive:
			return errors.New("file SVG rifiutato: direttive XML non consentite")
		case xml.StartElement:
			local := strings.ToLower(strings.TrimSpace(el.Name.Local))
			if !sawRoot {
				if local != "svg" {
					return errors.New("contenuto del file non valido: il file .svg non inizia con un elemento radice <svg>")
				}
				sawRoot = true
			}
			switch local {
			case "script", "foreignobject", "iframe", "object", "embed", "applet", "meta", "base":
				return fmt.Errorf("file SVG rifiutato: rilevato elemento attivo non sicuro <%s>", local)
			}
			for _, attr := range el.Attr {
				attrLocal := strings.ToLower(strings.TrimSpace(attr.Name.Local))
				if strings.HasPrefix(attrLocal, "on") {
					return fmt.Errorf("file SVG rifiutato: rilevato event handler attivo %q", attr.Name.Local)
				}
				normVal := stripASCIIWhitespaceAndControls(strings.ToLower(attr.Value))
				if strings.Contains(normVal, "javascript:") ||
					strings.Contains(normVal, "vbscript:") ||
					strings.Contains(normVal, "data:text/html") {
					return errors.New("file SVG rifiutato: rilevato URI attivo non sicuro negli attributi")
				}
			}
		}
	}
	if !sawRoot {
		return errors.New("contenuto del file non valido: elemento radice <svg> mancante")
	}
	return nil
}

func stripASCIIWhitespaceAndControls(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] > 0x20 && s[i] != 0x7f {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
