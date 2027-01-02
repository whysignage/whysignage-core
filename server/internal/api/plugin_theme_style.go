package api

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type pluginTheme struct {
	BG         string `json:"bg"`
	Surface    string `json:"surface"`
	Primary    string `json:"primary"`
	Accent     string `json:"accent"`
	Text       string `json:"text"`
	Muted      string `json:"muted"`
	FontFamily string `json:"fontFamily"`
}

func (t pluginTheme) valid() bool {
	for _, c := range []string{t.BG, t.Surface, t.Primary, t.Accent, t.Text, t.Muted} {
		if _, _, _, ok := parseHexRGB(c); !ok {
			return false
		}
	}
	return contrastRatio(t.Text, t.BG) >= 4.5 && contrastRatio(t.Text, t.Surface) >= 4.5 && validFontFamily(t.FontFamily)
}

func applyPluginTheme(raw []byte, theme pluginTheme, official bool) []byte {
	if !theme.valid() {
		return raw
	}
	idx := indexClosingHead(raw)
	if idx < 0 {
		return raw
	}
	var css strings.Builder
	fmt.Fprintf(&css, `<style data-whysignage-theme="1">:root{--ws-bg:%s;--ws-surface:%s;--ws-primary:%s;--ws-accent:%s;--ws-text:%s;--ws-muted:%s;--ws-font-family:%s;}`,
		theme.BG, theme.Surface, theme.Primary, theme.Accent, theme.Text, theme.Muted, strings.TrimSpace(theme.FontFamily))
	if official {
		pick := func(hex, tok string) string {
			if contrastRatio(hex, theme.BG) >= 4.5 && contrastRatio(hex, theme.Surface) >= 4.5 {
				return tok
			}
			return "var(--ws-text)"
		}
		fmt.Fprintf(&css, `html,body{background:var(--ws-bg);color:var(--ws-text);font-family:var(--ws-font-family);}`+
			`.card:not(.alert):not(.status):not([role="alert"]):not([role="status"]),.panel:not(.alert):not(.status):not([role="alert"]):not([role="status"]){background:var(--ws-surface);color:var(--ws-text);}`+
			`.muted:not(.alert):not(.status),.meta:not(.alert):not(.status){color:%s;}`+
			`h1:not(.alert):not(.status),h2:not(.alert):not(.status),h3:not(.alert):not(.status),h4:not(.alert):not(.status){color:%s;}`+
			`.alert :is(h1,h2,h3,h4,.muted,.meta),.status :is(h1,h2,h3,h4,.muted,.meta),[role="alert"] :is(h1,h2,h3,h4,.muted,.meta),[role="status"] :is(h1,h2,h3,h4,.muted,.meta){color:inherit;}`,
			pick(theme.Muted, "var(--ws-muted)"), pick(theme.Primary, "var(--ws-primary)"))
	}
	css.WriteString("</style>")
	out := make([]byte, 0, len(raw)+css.Len())
	return append(append(append(out, raw[:idx]...), css.String()...), raw[idx:]...)
}

func validFontFamily(s string) bool {
	if len(s) == 0 || len(s) > 140 {
		return false
	}
	for _, part := range strings.Split(s, ",") {
		tok := strings.Trim(part, " ")
		if tok == "" || (tok[0] == '"' || tok[0] == '\'') && (len(tok) < 3 || tok[len(tok)-1] != tok[0]) {
			return false
		}
		if tok[0] == '"' || tok[0] == '\'' {
			tok = tok[1 : len(tok)-1]
		} else if strings.HasPrefix(tok, "--") {
			return false
		}
		hasAlpha := false
		for i := 0; i < len(tok); i++ {
			b := tok[i]
			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
				hasAlpha = true
			} else if !((b >= '0' && b <= '9') || b == ' ' || b == '-') {
				return false
			}
		}
		if !hasAlpha {
			return false
		}
	}
	return true
}

func parseHexRGB(s string) (uint8, uint8, uint8, bool) {
	if len(s) != 7 || s[0] != '#' {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	return uint8(v >> 16), uint8(v >> 8), uint8(v), err == nil
}

func contrastRatio(a, b string) float64 {
	r1, g1, b1, ok1 := parseHexRGB(a)
	r2, g2, b2, ok2 := parseHexRGB(b)
	if !ok1 || !ok2 {
		return 0
	}
	lin := func(v uint8) float64 {
		c := float64(v) / 255.0
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	l1 := 0.2126*lin(r1) + 0.7152*lin(g1) + 0.0722*lin(b1)
	l2 := 0.2126*lin(r2) + 0.7152*lin(g2) + 0.0722*lin(b2)
	return (math.Max(l1, l2) + 0.05) / (math.Min(l1, l2) + 0.05)
}

func indexClosingHead(raw []byte) int {
	for i := 0; i <= len(raw)-7; i++ {
		if raw[i] != '<' || raw[i+1] != '/' || !strings.EqualFold(string(raw[i+2:i+6]), "head") {
			continue
		}
		k := i + 6
		for k < len(raw) && (raw[k] == ' ' || raw[k] == '\t' || raw[k] == '\r' || raw[k] == '\n') {
			k++
		}
		if k < len(raw) && raw[k] == '>' {
			return i
		}
	}
	return -1
}
