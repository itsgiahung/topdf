package odppptx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The units of the page: 1 cm is 360000 EMU, 1 pt is 12700 and 1 px is 9525.
const (
	emuCm = 360000
	emuPt = 12700
)

// length gives a length of the file in EMU. A share of the paper is a share of
// base. It tells whether there was a number at all.
func length(s string, base float64) (float64, bool) {
	v, unit, ok := split(s)
	if !ok {
		return 0, false
	}
	switch unit {
	case "":
		return v, true
	case "cm":
		return v * emuCm, true
	case "mm":
		return v * emuCm / 10, true
	case "in":
		return v * 914400, true
	case "pt":
		return v * emuPt, true
	case "pc":
		return v * emuPt * 12, true
	case "px":
		return v * 9525, true
	case "%":
		return base * v / 100, true
	}
	return 0, false
}

// emuOf gives a length in EMU, or def when it is missing or wrong.
func emuOf(s string, def float64) float64 {
	if v, ok := length(s, 0); ok {
		return v
	}
	return def
}

// points gives a font size in points. A share is a share of base.
func points(s string, base float64) (float64, bool) {
	v, unit, ok := split(s)
	if !ok {
		return 0, false
	}
	switch unit {
	case "pt", "px", "":
		if unit == "px" {
			return v * 9525 / emuPt, true
		}
		return v, true
	case "cm":
		return v * emuCm / emuPt, true
	case "mm":
		return v * emuCm / 10 / emuPt, true
	case "in":
		return v * 914400 / emuPt, true
	case "pc":
		return v * 12, true
	case "%":
		return base * v / 100, true
	}
	return 0, false
}

// share gives a percentage of the file from 0 to 1.
func share(s string) (float64, bool) {
	if !strings.HasSuffix(strings.TrimSpace(s), "%") {
		return 0, false
	}
	return fraction(s)
}

// fraction gives a percentage as a number of thousandths of a percent made
// from 0 to 1: the unit of a:alpha and of a:spcPct.
func fraction(s string) (float64, bool) {
	v, unit, ok := split(s)
	if !ok || unit != "%" {
		return 0, false
	}
	return clampF(v / 100), true
}

// split cuts a length into its number and its unit.
func split(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 40 {
		return 0, "", false
	}
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.' || s[i] == '-' || s[i] == '+' || s[i] == 'e' || s[i] == 'E') {
		i++
	}
	if i == 0 || s[0] == 'e' || s[0] == 'E' {
		return 0, "", false
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, "", false
	}
	return v, strings.ToLower(strings.TrimSpace(s[i:])), true
}

// number gives a plain number of the file.
func number(s string) (int64, bool) {
	v, unit, ok := split(s)
	if !ok || unit != "" {
		return 0, false
	}
	if v > math.MaxInt32 || v < math.MinInt32 {
		return 0, false
	}
	return int64(math.Round(v)), true
}

// colour gives an RRGGBB from the file, and whether there was one. A name that
// is not a colour of the web, and transparency, give nothing.
func colour(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return "", false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return "", false
		}
	}
	return strings.ToUpper(s[1:]), true
}

// colourOr gives the colour of a fill or of a line, or the one to use for
// "transparent" and for names of the palette.
func colourOr(s string, def string) string {
	if rgb, ok := colour(s); ok {
		return rgb
	}
	if v, ok := webColour(s); ok {
		return v
	}
	return def
}

var webPalette = map[string]string{
	"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "008000", "blue": "0000FF",
	"yellow": "FFFF00", "cyan": "00FFFF", "aqua": "00FFFF", "magenta": "FF00FF", "fuchsia": "FF00FF",
	"lime": "00FF00", "gray": "808080", "grey": "808080", "silver": "C0C0C0", "maroon": "800000",
	"navy": "000080", "olive": "808000", "purple": "800080", "teal": "008080", "orange": "FFA500",
	"darkblue": "00008B", "darkgreen": "006400", "darkred": "8B0000", "darkgray": "A9A9A9",
	"lightgray": "D3D3D3", "lightblue": "ADD8E6", "lightgreen": "90EE90", "darkcyan": "008B8B",
	"darkmagenta": "8B008B", "gold": "FFD700", "pink": "FFC0CB", "brown": "A52A2A", "violet": "EE82EE",
}

func webColour(s string) (string, bool) {
	v, ok := webPalette[strings.ToLower(strings.TrimSpace(s))]
	return v, ok
}

// blend gives the colour between two, of which share is the first: a pattern of
// a fill is not drawn, so its colour is spread over the colour behind it.
func blend(a, b string, share float64) string {
	x, err1 := strconv.ParseUint(a, 16, 32)
	y, err2 := strconv.ParseUint(b, 16, 32)
	if err1 != nil || err2 != nil {
		return a
	}
	share = clampF(share)
	mix := func(shift uint) uint64 {
		p := float64(x>>shift&255) * share
		q := float64(y>>shift&255) * (1 - share)
		return uint64(p + q + 0.5)
	}
	return fmt.Sprintf("%02X%02X%02X", mix(16), mix(8), mix(0))
}

// colourXML writes a colour with its opacity, the way DrawingML wants it.
func colourXML(rgb string, alpha float64) string {
	if alpha < 1 {
		return `<a:srgbClr val="` + rgb + `"><a:alpha val="` + num(int64(clampF(alpha)*100000)) + `"/></a:srgbClr>`
	}
	return `<a:srgbClr val="` + rgb + `"/>`
}

func clampF(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return max(0, min(1, v))
}

// clamp wraps a number of the file so that it stays a number a reader takes.
func clamp(v float64) int64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return max(-1<<30, min(1<<30, int64(math.Round(v))))
}

func num(v int64) string { return strconv.FormatInt(v, 10) }

func esc(s string) string { return ooxml.Escape(s) }

// emu gives a length of the file as a number of EMU, inside what a page holds.
func emu(s string, def int64) int64 {
	if v, ok := length(s, 0); ok {
		return clamp(v)
	}
	return def
}
