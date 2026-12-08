package api

import "strings"

const supportedLocalesList = "it, en, es, fr, de, pt-PT, pt-BR, pl, ru, zh, hi, ja, ar, he"

// normalizeSupportedLocale canonicalizes BCP-47 locale codes supported across WhySignage.
func normalizeSupportedLocale(raw string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	switch norm {
	case "it":
		return "it", true
	case "en":
		return "en", true
	case "es":
		return "es", true
	case "fr":
		return "fr", true
	case "de":
		return "de", true
	case "pt-pt", "pt":
		return "pt-PT", true
	case "pt-br":
		return "pt-BR", true
	case "pl":
		return "pl", true
	case "ru":
		return "ru", true
	case "zh", "zh-cn", "zh-hans":
		return "zh", true
	case "hi":
		return "hi", true
	case "ja", "ja-jp":
		return "ja", true
	case "ar":
		return "ar", true
	case "he":
		return "he", true
	default:
		return "", false
	}
}
