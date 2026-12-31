package api

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
)

//go:embed matchday_locale.js
var legacyMatchdayLocale []byte

// Only adapt the presentation of the audited 0.2.0 renderer. New SDK builds
// localize themselves. Never write translated bytes to the signed archive.
func matchdayPresentation(raw []byte) []byte {
	const legacy = "35e2f358f9d32d5055b8cf54bcf6f97ba3e3a42cae7d84c2886f15645430c623"
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != legacy {
		return raw
	}
	end := bytes.LastIndex(raw, []byte("</script>"))
	if end < 0 || len(raw)+len(legacyMatchdayLocale)+2 > 96<<10 {
		return raw
	}
	result := make([]byte, 0, len(raw)+len(legacyMatchdayLocale)+2)
	result = append(result, raw[:end]...)
	result = append(result, ';', '\n')
	result = append(result, legacyMatchdayLocale...)
	return append(result, raw[end:]...)
}
