package drawml

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The fills and lines of a shape: what it says itself, then what the placeholder
// it takes after says, then what its p:style takes from the theme's fmtScheme.

var fillNames = [6]string{"noFill", "solidFill", "gradFill", "blipFill", "pattFill", "grpFill"}

// fillOf gives the fill element of a place that holds one, such as a:spPr.
func fillOf(n *ooxml.Node) *ooxml.Node {
	if n == nil {
		return nil
	}
	for _, name := range fillNames {
		if n.Name == name {
			return n
		}
	}
	for _, name := range fillNames {
		if k := n.Kid(name); k != nil {
			return k
		}
	}
	return nil
}

// fill draws the fill of a shape. grp is the fill of the group it belongs to,
// for grpFill. It gives no fill when nothing is left to draw.
func (c *Context) fill(spPr, style *ooxml.Node, grp *ooxml.Node) (string, bool) {
	f := fillOf(spPr)
	var ph string
	base := c.styleFill(style) // of the shape itself, so before the placeholder's
	if base != nil {
		ph, _, _ = c.Theme.Color(style.Kid("fillRef"), c.Roles, "")
	}
	if base != nil && (f == nil || f.Name == "gradFill" && f.Kid("gsLst") == nil) {
		if lin := f.Kid("lin"); lin != nil && base.Name == "gradFill" { // only the direction is its own
			base = &ooxml.Node{Name: base.Name, Attrs: base.Attrs, Kids: []*ooxml.Node{base.Kid("gsLst"), lin}}
		}
		f = base
	}
	if f == nil {
		for _, src := range c.sources(spPr)[1:] {
			if f = fillOf(src); f != nil {
				break
			}
		}
	}
	return c.fillXML(f, ph, grp, 0)
}

// fillXML writes one fill. depth keeps a group fill from calling itself.
func (c *Context) fillXML(f *ooxml.Node, ph string, grp *ooxml.Node, depth int) (string, bool) {
	if f == nil {
		return `<a:noFill/>`, false
	}
	switch f.Name {
	case "noFill":
		return `<a:noFill/>`, false
	case "solidFill":
		if s, ok := c.colorOf(f, ph); ok {
			return `<a:solidFill>` + s + `</a:solidFill>`, true
		}
		return `<a:noFill/>`, false
	case "gradFill":
		if s, ok := c.gradient(f, ph); ok {
			return s, true
		}
		return `<a:noFill/>`, false
	case "blipFill":
		if id := c.image(f.Kid("blip"), false, false); id != "" {
			return `<a:blipFill><a:blip r:embed="` + id + `"/>` + srcRect(f.Kid("srcRect"), false, false) +
				`<a:stretch><a:fillRect/></a:stretch></a:blipFill>`, true
		}
		return `<a:noFill/>`, false
	case "pattFill":
		// Patterns are not drawn, so the middle of the two colours stands for one.
		fs, fok := c.colorOf(f.Kid("fgClr"), ph)
		bs, bok := c.colorOf(f.Kid("bgClr"), ph)
		switch {
		case fok && bok:
			return `<a:solidFill>` + mix(fs, bs) + `</a:solidFill>`, true
		case fok:
			return `<a:solidFill>` + fs + `</a:solidFill>`, true
		case bok:
			return `<a:solidFill>` + bs + `</a:solidFill>`, true
		}
		return `<a:noFill/>`, false
	case "grpFill":
		if grp != nil && depth < 4 {
			return c.fillXML(fillOf(grp), ph, nil, depth+1)
		}
	}
	return `<a:noFill/>`, false
}

// gradient writes the stops of a gradient with the colours they resolve to. The
// renderer draws a plain one well; one with glass, one that follows a circle and one
// in a turned shape become a picture.
func (c *Context) gradient(f *ooxml.Node, ph string) (string, bool) {
	var stops []stop
	clear := true
	for _, gs := range f.Kid("gsLst").All("gs") {
		rgb, alpha, ok := c.Theme.Color(gs, c.Roles, ph)
		if !ok || len(stops) > 100 {
			continue
		}
		v := rgbOf(`val="` + rgb + `"`)
		stops = append(stops, stop{float64(clampN(gs.Int("pos", 0), 0, 100000)) / 100000,
			[4]float64{float64(v[0]), float64(v[1]), float64(v[2]), alpha}})
		clear = clear && alpha <= 0
	}
	if len(stops) == 0 || clear {
		return "", false
	}
	// Files give the stops in any order; the renderer wants them in theirs.
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].pos < stops[j].pos })
	glass, same := false, true
	for _, s := range stops {
		glass = glass || s.color[3] < 1
		same = same && s.color == stops[0].color
	}
	if c.inLine || same {
		return stops[len(stops)/2].solid(), true
	}
	path := f.Kid("path")
	turned := c.turned != spin{} && f.Bool("rotWithShape", true)
	if glass || turned || path.Attr("path") == "circle" {
		if id := c.gradientPicture(stops, f.Kid("lin").Int("ang", 0), path); id != "" {
			return `<a:blipFill><a:blip r:embed="` + id + `"/><a:stretch><a:fillRect/></a:stretch></a:blipFill>`, true
		}
	}
	var b strings.Builder
	b.WriteString(`<a:gradFill rotWithShape="0"><a:gsLst>`)
	for _, s := range stops {
		b.WriteString(`<a:gs pos="` + num(int64(s.pos*100000+0.5)) + `">` + s.srgb() + `</a:gs>`)
	}
	b.WriteString(`</a:gsLst>`)
	if path != nil {
		b.WriteString(`<a:path path="` + esc(plainOr(path.Attr("path"), "rect")) + `">`)
		if r := path.Kid("fillToRect"); r != nil {
			b.WriteString(`<a:fillToRect l="` + num(r.Int("l", 0)) + `" t="` + num(r.Int("t", 0)) +
				`" r="` + num(r.Int("r", 0)) + `" b="` + num(r.Int("b", 0)) + `"/>`)
		}
		b.WriteString(`</a:path>`)
	} else {
		b.WriteString(`<a:lin ang="` + num(f.Kid("lin").Int("ang", 0)) + `" scaled="0"/>`)
	}
	b.WriteString(`</a:gradFill>`)
	return b.String(), true
}

// stop is one colour of a gradient: red, green and blue to 255, opacity to 1.
type stop struct {
	pos   float64
	color [4]float64
}

func (s stop) srgb() string {
	return `<a:srgbClr val="` + hexOf(int64(s.color[0]), int64(s.color[1]), int64(s.color[2])) + `"/>`
}

func (s stop) solid() string {
	return `<a:solidFill><a:srgbClr val="` + hexOf(int64(s.color[0]), int64(s.color[1]), int64(s.color[2])) + `"><a:alpha val="` + num(int64(s.color[3]*100000)) + `"/></a:srgbClr></a:solidFill>`
}

// gradientPicture draws a gradient over the size of the shape in hand. It gives ""
// when it can not.
func (c *Context) gradientPicture(stops []stop, ang int64, path *ooxml.Node) string {
	const size = 256
	w, h := max(1, float64(c.size.W)), max(1, float64(c.size.H))
	sin, cos := math.Sincos(float64(ang%fullTurn) / fullTurn * 2 * math.Pi)
	var focus [4]float64 // left, top, right, bottom, of the middle of a path
	for i, side := range [4]string{"l", "t", "r", "b"} {
		focus[i] = float64(clampN(path.Kid("fillToRect").Int(side, 0), 0, 100000)) / 100000
	}
	kind := path.Attr("path")
	key := fmt.Sprint("gradient ", stops, ang, kind, focus, int(w/h*100))
	if id, ok := c.Doc.Known(key); ok {
		return id
	}
	c.steps += 100
	at := func(x, y float64) float64 {
		switch kind {
		case "":
			return ((x-0.5)*w*cos+(y-0.5)*h*sin)/(math.Abs(w*cos)+math.Abs(h*sin)) + 0.5
		case "circle":
			fx, fy := (focus[0]+1-focus[2])/2, (focus[1]+1-focus[3])/2
			return math.Hypot(x-fx, y-fy) / math.Hypot(max(fx, 1-fx), max(fy, 1-fy))
		}
		out := 0.0
		for _, d := range [4][2]float64{{focus[0] - x, focus[0]}, {focus[1] - y, focus[1]}, {x - 1 + focus[2], focus[2]}, {y - 1 + focus[3], focus[3]}} {
			if d[1] > 0 {
				out = max(out, d[0]/d[1])
			}
		}
		return out
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			t := at((float64(x)+0.5)/size, (float64(y)+0.5)/size)
			i := sort.Search(len(stops), func(i int) bool { return stops[i].pos > t })
			a, b := stops[max(i-1, 0)], stops[min(i, len(stops)-1)]
			share := 0.0
			if b.pos > a.pos {
				share = max(0, min(1, (t-a.pos)/(b.pos-a.pos)))
			}
			for k := range 4 {
				v := a.color[k] + (b.color[k]-a.color[k])*share
				if k == 3 {
					v *= 255
				}
				img.Pix[y*img.Stride+4*x+k] = uint8(max(0, min(255, v+0.5)))
			}
		}
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return ""
	}
	return c.Doc.Picture(key, out.Bytes())
}

// adjust is what a picture asks to be done to its pixels.
type adjust struct {
	share            float64 // of its opacity
	bright, contrast float64 // from -1 to 1
	gray, duo        bool
	dark, light      [3]float64 // the two colours of a duotone, to 255
	flipH, flipV     bool
}

// adjustOf reads what a blip says to do with its colours.
func (c *Context) adjustOf(blip *ooxml.Node) adjust {
	a := adjust{share: float64(clampN(blip.Kid("alphaModFix").Int("amt", 100000), 0, 100000)) / 100000}
	if l := blip.Kid("lum"); l != nil {
		a.bright = float64(clampN(l.Int("bright", 0), -100000, 100000)) / 100000
		a.contrast = float64(clampN(l.Int("contrast", 0), -100000, 100000)) / 100000
	}
	a.gray = blip.Kid("grayscl") != nil
	if d := blip.Kid("duotone"); d != nil && len(d.Kids) == 2 {
		var two [2][3]float64
		for i, k := range d.Kids {
			rgb, _, ok := c.Theme.Color(&ooxml.Node{Kids: []*ooxml.Node{k}}, c.Roles, "")
			if !ok {
				return a
			}
			for j, v := range rgbOf(`val="` + rgb + `"`) {
				two[i][j] = float64(v)
			}
		}
		a.duo, a.dark, a.light = true, two[0], two[1]
	}
	return a
}

// adjusted gives the picture changed as asked, or as it is when that fails.
func (c *Context) adjusted(data []byte, a adjust) []byte {
	const most = 12 << 20
	conf, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || conf.Width < 1 || conf.Height < 1 || conf.Width > most/conf.Height {
		return data
	}
	c.steps += conf.Width * conf.Height / 500
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
	gain := 1 + a.contrast
	if a.contrast > 0 {
		gain = 1 / max(0.01, 1-a.contrast)
	}
	var curve [256]uint8
	for i := range curve {
		curve[i] = uint8(max(0, min(255, (float64(i)-127.5)*gain+127.5+a.bright*255+0.5)))
	}
	for i := 0; i < len(img.Pix); i += 4 {
		p := img.Pix[i : i+4]
		if a.gray || a.duo {
			y := (299*int(p[0]) + 587*int(p[1]) + 114*int(p[2]) + 500) / 1000
			p[0], p[1], p[2] = uint8(y), uint8(y), uint8(y)
		}
		if a.duo {
			t := float64(p[0]) / 255
			for k := range 3 {
				p[k] = uint8(a.dark[k] + (a.light[k]-a.dark[k])*t + 0.5)
			}
		}
		for k := range 3 {
			p[k] = curve[p[k]]
		}
		p[3] = uint8(float64(p[3])*a.share + 0.5)
	}
	out := img
	if a.flipH || a.flipV {
		out = image.NewNRGBA(img.Rect)
		for y := range h {
			for x := range w {
				tx, ty := x, y
				if a.flipH {
					tx = w - 1 - x
				}
				if a.flipV {
					ty = h - 1 - y
				}
				copy(out.Pix[ty*out.Stride+4*tx:][:4], img.Pix[y*img.Stride+4*x:][:4])
			}
		}
	}
	var buf bytes.Buffer
	if (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, out) != nil {
		return data
	}
	return buf.Bytes()
}

// colorOf gives the colour of a fill or of a colour element, ready for XML.
func (c *Context) colorOf(n *ooxml.Node, ph string) (string, bool) {
	rgb, alpha, ok := c.Theme.Color(n, c.Roles, ph)
	if !ok {
		return "", false
	}
	if alpha < 1 {
		return `<a:srgbClr val="` + rgb + `"><a:alpha val="` + num(int64(alpha*100000)) + `"/></a:srgbClr>`, true
	}
	return `<a:srgbClr val="` + rgb + `"/>`, true
}

// mix gives the middle of two colours, as a shape element.
func mix(a, b string) string {
	x := rgbOf(a)
	y := rgbOf(b)
	return `<a:srgbClr val="` + hexOf((x[0]+y[0])/2, (x[1]+y[1])/2, (x[2]+y[2])/2) + `"/>`
}

func rgbOf(s string) [3]int64 {
	v, err := strconv.ParseUint(rgbString(s), 16, 32)
	if err != nil {
		return [3]int64{}
	}
	return [3]int64{int64(v >> 16 & 255), int64(v >> 8 & 255), int64(v & 255)}
}

// rgbString takes the value of an RRGGBB from what colorOf wrote.
func rgbString(s string) string {
	i := strings.Index(s, `val="`)
	if i < 0 {
		return ""
	}
	s = s[i+5:]
	if j := strings.IndexByte(s, '"'); j >= 0 {
		s = s[:j]
	}
	return s
}

func hexOf(r, g, b int64) string {
	const digits = "0123456789ABCDEF"
	out := [6]byte{}
	for i, v := range [3]int64{r, g, b} {
		out[2*i] = digits[(v>>4)&15]
		out[2*i+1] = digits[v&15]
	}
	return string(out[:])
}

// line draws the line of a shape, or says that it has none.
func (c *Context) line(spPr, style *ooxml.Node, ph string) (string, bool) {
	own := spPr.Kid("ln")
	base := c.styleLine(style)
	for _, src := range c.sources(spPr)[1:] {
		if own == nil && base == nil {
			own = src.Kid("ln")
		}
	}
	if base != nil {
		if rgb, _, ok := c.Theme.Color(style.Kid("lnRef"), c.Roles, ""); ok {
			ph = rgb
		}
	}
	if own == nil && base == nil {
		return `<a:ln><a:noFill/></a:ln>`, false
	}
	if own.Attr("w") == "" && base != nil && own == nil {
		own = base
	}
	f := fillOf(own)
	if f == nil {
		f = fillOf(base)
	}
	if f == nil || f.Name == "noFill" {
		return `<a:ln><a:noFill/></a:ln>`, false
	}
	c.inLine = true
	paint, ok := c.fillXML(f, ph, nil, 0)
	c.inLine = false
	if !ok {
		return `<a:ln><a:noFill/></a:ln>`, false
	}
	width := int64(9525)
	for _, src := range []*ooxml.Node{own, base} {
		if src != nil && src.Attr("w") != "" {
			width = clampN(intOf(src, "w", 9525), 0, 1<<24)
			break
		}
	}
	var b strings.Builder
	b.WriteString(`<a:ln w="` + num(width) + `"`)
	if cap := own.Attr("cap"); cap != "" {
		b.WriteString(` cap="` + esc(cap) + `"`)
	} else if base != nil && base.Attr("cap") != "" {
		b.WriteString(` cap="` + esc(base.Attr("cap")) + `"`)
	}
	b.WriteString(`>` + paint)
	if d := own.Kid("prstDash"); d != nil {
		b.WriteString(`<a:prstDash val="` + esc(plainOr(d.Val(), "solid")) + `"/>`)
	} else if d := base.Kid("prstDash"); d != nil {
		b.WriteString(`<a:prstDash val="` + esc(plainOr(d.Val(), "solid")) + `"/>`)
	}
	for _, name := range []string{"headEnd", "tailEnd"} {
		e := own.Kid(name)
		if e == nil {
			e = base.Kid(name)
		}
		if e != nil && e.Attr("type") != "" {
			b.WriteString(`<a:` + name + ` type="` + esc(plainOr(e.Attr("type"), "none")) + `"`)
			for _, a := range []string{"w", "len"} {
				if e.Attr(a) != "" {
					b.WriteString(` ` + a + `="` + esc(plainOr(e.Attr(a), "med")) + `"`)
				}
			}
			b.WriteString(`/>`)
		}
	}
	b.WriteString(`</a:ln>`)
	return b.String(), true
}

// styleFill gives the fill that p:style/a:fillRef names in the theme.
func (c *Context) styleFill(style *ooxml.Node) *ooxml.Node {
	return c.styleEntry("fillStyleLst", style.Kid("fillRef").Int("idx", 0))
}

// styleLine gives the line that p:style/a:lnRef names in the theme.
func (c *Context) styleLine(style *ooxml.Node) *ooxml.Node {
	return c.styleEntry("lnStyleLst", style.Kid("lnRef").Int("idx", 0))
}

// styleEntry gives an entry of a list of the theme's format scheme: 1 is the
// first. An index above 1000 names a:bgFillStyleLst.
func (c *Context) styleEntry(list string, idx int64) *ooxml.Node {
	if list == "fillStyleLst" && idx > 1000 {
		list, idx = "bgFillStyleLst", idx-1000
	}
	if idx < 1 || idx > 1000 {
		return nil
	}
	entries := c.Theme.Node.Kid("themeElements", "fmtScheme", list)
	if entries == nil || idx > int64(len(entries.Kids)) {
		return nil
	}
	return entries.Kids[idx-1]
}

// fontColor gives the colour that p:style/a:fontRef names, the last resort of
// the text of a shape.
func (c *Context) fontColor(style *ooxml.Node) string {
	ref := style.Kid("fontRef")
	if ref == nil {
		return ""
	}
	rgb, _, ok := c.Theme.Color(ref, c.Roles, "")
	if !ok {
		return ""
	}
	return rgb
}

func clampN(v, lo, hi int64) int64 { return max(lo, min(hi, v)) }

// plainOr keeps a value that is only letters and digits, or the fallback.
func plainOr(v, def string) string {
	if v == "" || len(v) > 40 {
		return def
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return def
		}
	}
	return v
}
