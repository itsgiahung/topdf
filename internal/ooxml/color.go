package ooxml

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Theme holds the colours and fonts that a document names by their role.
type Theme struct {
	Colors       map[string]string // dk1 lt1 dk2 lt2 accent1 to accent6 hlink folHlink, as RRGGBB
	Major, Minor string            // Latin fonts of titles and text
	Node         *Node             // the whole a:theme, for fmtScheme; nil when missing
}

// ReadTheme reads a theme part. What is missing comes from Office's own theme.
func ReadTheme(f *File, part string) (*Theme, error) {
	root, err := f.XML(part)
	if err != nil {
		return nil, err
	}
	t := &Theme{Node: root, Major: "Calibri Light", Minor: "Calibri", Colors: map[string]string{
		"dk1": "000000", "lt1": "FFFFFF", "dk2": "44546A", "lt2": "E7E6E6",
		"accent1": "4472C4", "accent2": "ED7D31", "accent3": "A5A5A5", "accent4": "FFC000", "accent5": "5B9BD5", "accent6": "70AD47",
		"hlink": "0563C1", "folHlink": "954F72",
	}}
	if scheme := root.Kid("themeElements", "clrScheme"); scheme != nil {
		for _, k := range scheme.Kids {
			if c, _, ok := t.Color(k, nil, ""); ok {
				t.Colors[k.Name] = c
			}
		}
	}
	fonts := root.Kid("themeElements", "fontScheme")
	if s := fonts.Kid("majorFont", "latin").Attr("typeface"); s != "" {
		t.Major = s
	}
	if s := fonts.Kid("minorFont", "latin").Attr("typeface"); s != "" {
		t.Minor = s
	}
	return t, nil
}

// Color resolves the first colour element inside n (n itself may be one) to
// RRGGBB and its opacity from 0 to 1. roles maps names such as bg1 and tx1 to
// theme names (p:clrMap); nil is the usual map. ph stands for phClr.
func (t *Theme) Color(n *Node, roles map[string]string, ph string) (rgb string, alpha float64, ok bool) {
	if n == nil {
		return "", 0, false
	}
	base := ""
	switch n.Name {
	case "srgbClr":
		base = n.Val()
	case "scrgbClr":
		// Shares of light, not of the stored value.
		ch := func(name string) float64 { return toSRGB(clamp(float64(n.Int(name, 0)) / 100000)) }
		base = hex(ch("r"), ch("g"), ch("b"))
	case "hslClr":
		r, g, b := fromHSL(float64(n.Int("hue", 0))/21600000, clamp(float64(n.Int("sat", 0))/100000), clamp(float64(n.Int("lum", 0))/100000))
		base = hex(r, g, b)
	case "sysClr":
		if base = n.Attr("lastClr"); base == "" {
			if base = "000000"; strings.HasPrefix(n.Val(), "window") && n.Val() != "windowText" {
				base = "FFFFFF"
			}
		}
	case "prstClr":
		base = preset(n.Val())
	case "schemeClr":
		name := n.Val()
		if to := roles[name]; to != "" {
			name = to
		} else if to := usualRoles[name]; to != "" {
			name = to
		}
		if base = t.Colors[name]; name == "phClr" {
			base = ph
		}
	default:
		for _, k := range n.Kids {
			if rgb, alpha, ok = t.Color(k, roles, ph); ok {
				return rgb, alpha, true
			}
		}
		return "", 0, false
	}
	v, err := strconv.ParseUint(base, 16, 32)
	if err != nil || len(base) != 6 {
		return "", 0, false
	}
	r, g, b := float64(v>>16)/255, float64(v>>8&255)/255, float64(v&255)/255
	alpha = 1
	for _, m := range n.Kids {
		x := float64(m.Int("val", 0)) / 100000
		switch m.Name {
		case "alpha":
			alpha = clamp(x)
		case "alphaMod":
			alpha = clamp(alpha * x)
		case "tint", "shade": // DrawingML mixes with white or black as light, not as stored
			white := 0.0
			if m.Name == "tint" {
				white = 1 - x
			}
			mix := func(v float64) float64 { return toSRGB(clamp(toLinear(v)*x + white)) }
			r, g, b = mix(r), mix(g), mix(b)
		case "inv":
			r, g, b = 1-r, 1-g, 1-b
		case "gray":
			r = 0.299*r + 0.587*g + 0.114*b
			g, b = r, r
		case "lumMod", "lumOff", "lum", "satMod", "satOff", "sat", "hueMod", "hueOff", "hue":
			h, s, l := toHSL(r, g, b)
			switch m.Name {
			case "lumMod":
				l *= x
			case "lumOff":
				l += x
			case "lum":
				l = x
			case "satMod":
				s *= x
			case "satOff":
				s += x
			case "sat":
				s = x
			case "hueMod":
				h *= x
			case "hueOff":
				h += x * 100000 / 21600000
			case "hue":
				h = x * 100000 / 21600000
			}
			r, g, b = fromHSL(h, clamp(s), clamp(l))
		}
		r, g, b = clamp(r), clamp(g), clamp(b)
	}
	return hex(r, g, b), alpha, true
}

// Tint lightens (above 0) or darkens a colour the way a spreadsheet does.
func Tint(rgb string, by float64) string {
	v, err := strconv.ParseUint(rgb, 16, 32)
	if err != nil || by == 0 || math.IsNaN(by) {
		return rgb
	}
	h, s, l := toHSL(float64(v>>16&255)/255, float64(v>>8&255)/255, float64(v&255)/255)
	if by < 0 {
		l *= 1 + by
	} else {
		l = l*(1-by) + by
	}
	return hex(fromHSL(h, s, clamp(l)))
}

var usualRoles = map[string]string{"bg1": "lt1", "tx1": "dk1", "bg2": "lt2", "tx2": "dk2"}

func clamp(v float64) float64 { return max(0, min(1, v)) }

// toSRGB and toLinear are the two ways between a share of light and a stored value.
func toSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func toLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func hex(r, g, b float64) string {
	return fmt.Sprintf("%02X%02X%02X", int(clamp(r)*255+.5), int(clamp(g)*255+.5), int(clamp(b)*255+.5))
}

func toHSL(r, g, b float64) (h, s, l float64) {
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	if s = d / (hi + lo); l > 0.5 {
		s = d / (2 - hi - lo)
	}
	switch hi {
	case r:
		h = (g - b) / d
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	if h < 0 {
		h += 6
	}
	return h / 6, s, l
}

func fromHSL(h, s, l float64) (r, g, b float64) {
	h -= math.Floor(h)
	a := s * min(l, 1-l)
	f := func(n float64) float64 {
		k := math.Mod(n+h*12, 12)
		return l - a*max(-1, min(k-3, 9-k, 1))
	}
	return f(0), f(8), f(4)
}

// preset knows the names of colours that files really use, with the short forms
// dk, lt and med of Office.
func preset(name string) string {
	name = strings.ToLower(name)
	for short, long := range map[string]string{"dk": "dark", "lt": "light", "med": "medium"} {
		if strings.HasPrefix(name, short) && !strings.HasPrefix(name, long) {
			name = long + name[len(short):]
		}
	}
	return presets[strings.ReplaceAll(name, "grey", "gray")]
}

var presets = map[string]string{
	"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "008000", "blue": "0000FF", "yellow": "FFFF00",
	"cyan": "00FFFF", "aqua": "00FFFF", "magenta": "FF00FF", "fuchsia": "FF00FF", "lime": "00FF00", "gray": "808080",
	"silver": "C0C0C0", "maroon": "800000", "navy": "000080", "olive": "808000", "purple": "800080", "teal": "008080",
	"orange": "FFA500", "brown": "A52A2A", "pink": "FFC0CB", "gold": "FFD700", "beige": "F5F5DC", "ivory": "FFFFF0",
	"indigo": "4B0082", "violet": "EE82EE", "tan": "D2B48C", "khaki": "F0E68C", "coral": "FF7F50", "salmon": "FA8072",
	"tomato": "FF6347", "crimson": "DC143C", "turquoise": "40E0D0", "skyblue": "87CEEB", "steelblue": "4682B4",
	"royalblue": "4169E1", "slateblue": "6A5ACD", "forestgreen": "228B22", "limegreen": "32CD32", "seagreen": "2E8B57",
	"whitesmoke": "F5F5F5", "gainsboro": "DCDCDC", "dimgray": "696969", "slategray": "708090",
	"darkblue": "00008B", "darkcyan": "008B8B", "darkgray": "A9A9A9", "darkgreen": "006400", "darkmagenta": "8B008B",
	"darkorange": "FF8C00", "darkred": "8B0000", "darkviolet": "9400D3", "darkslategray": "2F4F4F",
	"lightblue": "ADD8E6", "lightcyan": "E0FFFF", "lightgray": "D3D3D3", "lightgreen": "90EE90", "lightpink": "FFB6C1",
	"lightyellow": "FFFFE0", "lightskyblue": "87CEFA", "lightsteelblue": "B0C4DE", "mediumblue": "0000CD",
	"mediumpurple": "9370DB", "mediumseagreen": "3CB371", "cornflowerblue": "6495ED", "dodgerblue": "1E90FF",
	"deepskyblue": "00BFFF", "firebrick": "B22222", "chocolate": "D2691E", "sienna": "A0522D", "goldenrod": "DAA520",
	"hotpink": "FF69B4", "deeppink": "FF1493", "orchid": "DA70D6", "plum": "DDA0DD", "lavender": "E6E6FA",
	"greenyellow": "ADFF2F", "chartreuse": "7FFF00", "springgreen": "00FF7F", "yellowgreen": "9ACD32", "wheat": "F5DEB3",
}
