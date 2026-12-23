package docxpdf

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/h0rn3t/docx2pdf/document/fonts"
	"golang.org/x/image/font/sfnt"
)

// Lines end where they do in Office only when the letters are as wide. So a
// font that this computer lacks is made of a free one, its letters stretched to
// the widths of the real one. widths.gz has those: a line for each face, made by
// TestWriteWidths.
//
//go:embed widths.gz
var widthsFile []byte

// measured is what is known of a font that is not there, in 1/2048 of its size.
type measured struct {
	lines  [9]int // see lineTables
	widths []int  // of alphabet, 0 for the letters it lacks
	// Pairs that stand closer or wider, by the class of the first letter and of
	// the second; nil when unknown.
	first, second, kern []int
	signs               map[rune]sign // of a font of signs, instead of the widths
}

type sign struct {
	width int
	box   [4]int // left, bottom, right, top
}

// alphabet is what most text needs: Latin with Vietnamese, Greek, Cyrillic.
var alphabet = sync.OnceValue(func() (all []rune) {
	for _, span := range [][2]rune{{0x20, 0x7E}, {0xA0, 0x17F}, {0x192, 0x192}, {0x1A0, 0x1A1}, {0x1AF, 0x1B0}, {0x218, 0x21B}, {0x2C6, 0x2DD},
		{0x37E, 0x3CE}, {0x400, 0x45F}, {0x490, 0x491}, {0x1EA0, 0x1EF9}, {0x2010, 0x2027}, {0x2030, 0x203A}, {0x20AB, 0x20AC}, {0x2116, 0x2116}, {0x2122, 0x2122},
		{0x2190, 0x2195}, {0x2212, 0x221E}, {0x2248, 0x2265}, {0x25A0, 0x25CF}} {
		for r := span[0]; r <= span[1]; r++ {
			all = append(all, r)
		}
	}
	return all
})

// lineTables are the places of the numbers that say how high a line is: ascent,
// descent and gap, first those of hhea, then the two sets of OS/2.
var lineTables = [9]struct {
	table string
	at    int
}{{"hhea", 4}, {"hhea", 6}, {"hhea", 8}, {"OS/2", 68}, {"OS/2", 70}, {"OS/2", 72}, {"OS/2", 74}, {"OS/2", 76}, {"OS/2", 62}}

const useTypo = 1 << 7 // of the last of them, the flags

var widths = sync.OnceValue(func() map[face]measured {
	out := map[face]measured{}
	z, err := gzip.NewReader(bytes.NewReader(widthsFile))
	if err != nil {
		return out
	}
	text, _ := io.ReadAll(z)
	for line := range strings.Lines(string(text)) {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 3 && len(fields) != 6 {
			continue
		}
		var m measured
		var all []int
		signs := strings.HasSuffix(fields[0], " signs")
		for i, n := range strings.Fields(fields[2]) {
			if v, _ := strconv.Atoi(n); i < len(m.lines) {
				m.lines[i] = v
			} else if signs {
				all = append(all, v)
			} else {
				m.widths = append(m.widths, v)
			}
		}
		if signs {
			m.widths, m.signs = make([]int, len(alphabet())), map[rune]sign{}
			for s := range slices.Chunk(all, 6) {
				if len(s) == 6 {
					m.signs[rune(s[0])] = sign{s[1], [4]int(s[2:])}
				}
			}
		}
		if len(fields) == 6 {
			for i, to := range []*[]int{&m.first, &m.second, &m.kern} {
				for _, n := range strings.Fields(fields[3+i]) {
					v, _ := strconv.Atoi(n)
					*to = append(*to, v)
				}
			}
		}
		out[face{fields[0], strings.Contains(fields[1], "b"), strings.Contains(fields[1], "i")}] = m
	}
	// Windows gives documents that ask for the first the second.
	out[face{family: "ms sans serif"}] = out[face{family: "microsoft sans serif"}]
	// Its Latin letters are those of Arial, its lines 1.3 times as high as the
	// letters, as of any font for Chinese.
	out[face{family: "arial unicode ms"}] = measured{lines: [9]int{2601, -967, 0, 2601, -967, 0, 2601, 967, 0}, widths: make([]int, len(alphabet()))}
	return out
})

var places = sync.OnceValue(func() map[rune]int {
	out := map[rune]int{}
	for i, r := range alphabet() {
		out[r] = i
	}
	return out
})

// Widths gives the widths of the letters of a font whose stand-in is made here,
// in parts of its size, so that others measure text as it will be drawn. It is
// nil for any other font; the family is in small letters.
func Widths(family string, bold, italic bool) func(rune) (float64, bool) {
	m, ok := widths()[face{family, bold, italic}]
	if !ok || len(m.widths) != len(alphabet()) {
		return nil
	}
	return func(r rune) (float64, bool) {
		i, ok := places()[r]
		if !ok || m.widths[i] == 0 {
			return 0, false
		}
		return float64(m.widths[i]) / 2048, true
	}
}

// withSerifs and narrowed choose the free font that looks most like another.
var withSerifs = []string{"cambria", "georgia", "palatino linotype", "book antiqua", "constantia", "sylfaen", "aptos serif", "century schoolbook", "bookman old style"}
var likeCalibri = []string{"aptos", "calibri light", "corbel", "candara", "segoe ui", "trebuchet ms"}

var made sync.Map // face → []byte

// double makes a stand-in for a font that is not there; nil when its widths are
// not known.
func double(f face) []byte {
	m, ok := widths()[f]
	if !ok || len(m.widths) != len(alphabet()) {
		return nil
	}
	if font, ok := made.Load(f); ok {
		return font.([]byte)
	}
	starts := func(name string) bool { return strings.HasPrefix(f.family, name) }
	base := fonts.Sans
	switch {
	case slices.ContainsFunc(withSerifs, starts):
		base = fonts.Serif
	case slices.ContainsFunc(likeCalibri, starts):
		base = fonts.Carlito
	case f.family == "consolas" || strings.HasSuffix(f.family, "mono"):
		base = fonts.Mono
	}
	var font []byte
	if strings.HasSuffix(f.family, "dings signs") { // it has more of them
		data, _ := os.ReadFile(index()[face{family: "noto sans symbols 2"}])
		font = stretch(data, f, m)
	}
	if font == nil {
		font = stretch(mend(fonts.Bytes(base, f.bold, f.italic)), f, m)
	}
	made.Store(f, font)
	return font
}

// setLines changes how high the lines of every font in a file are: ascent,
// descent and gap in 1/2048 of the size.
func setLines(file []byte, lines [3]int) {
	starts := []int{0}
	if bytes.HasPrefix(file, []byte("ttcf")) {
		starts = nil
		for i := range min(int(be32(file, 8)), 100) {
			starts = append(starts, int(be32(file, 12+4*i)))
		}
	}
	for _, start := range starts {
		t := tablesAt(file, start)
		units := int(be(t["head"], 18))
		if len(t["hhea"]) < 10 || len(t["OS/2"]) < 78 {
			continue
		}
		for i, place := range lineTables[:8] {
			v := lines[i%3]
			if i > 5 && v < 0 { // the last two are written without a sign
				v = -v
			}
			binary.BigEndian.PutUint16(t[place.table][place.at:], uint16(v*units/2048))
		}
	}
}

func tablesOf(font []byte) map[string][]byte { return tablesAt(font, 0) }

// tablesAt cuts a font file into its tables; nil when it is damaged.
func tablesAt(font []byte, start int) map[string][]byte {
	tables := map[string][]byte{}
	for i := range int(be(font, start+4)) {
		at := start + 12 + 16*i
		if at+16 > len(font) {
			return nil
		}
		from, size := int(be32(font, at+8)), int(be32(font, at+12))
		if from < 0 || size < 0 || from > len(font)-size {
			return nil
		}
		tables[string(font[at:at+4])] = font[from : from+size : from+size]
	}
	return tables
}

// stretch gives a font with the letters of another one, each as wide as m says.
// The licence of the free fonts wants a changed one to have another name.
func stretch(font []byte, name face, m measured) []byte {
	parsed, err := sfnt.Parse(font)
	t := tablesOf(font)
	if err != nil || t == nil {
		return nil
	}
	units := int(be(t["head"], 18))
	scale := func(v int) int { return (v*units + 1024) / 2048 }
	count, longs := int(be(t["maxp"], 4)), int(be(t["hhea"], 34))
	if units == 0 || longs == 0 || longs > count || len(t["hmtx"]) < 4*longs {
		return nil
	}
	old := func(i int) int { return int(be(t["hmtx"], 4*min(i, longs-1))) }
	advance := make([]int, count)
	known, before := 0, 0
	var b sfnt.Buffer
	for i, r := range alphabet() {
		n, err := parsed.GlyphIndex(&b, r)
		if g := int(n); err == nil && g > 0 && g < count && m.widths[i] > 0 && advance[g] == 0 {
			advance[g] = scale(m.widths[i])
			known, before = known+advance[g], before+old(g)
		}
	}
	boxes := map[int][4]int{}
	for r, s := range m.signs {
		if n, err := parsed.GlyphIndex(&b, r); err == nil && n > 0 && int(n) < count {
			advance[n], boxes[int(n)] = scale(s.width), [4]int{scale(s.box[0]), scale(s.box[1]), scale(s.box[2]), scale(s.box[3])}
		}
	}
	if known == 0 || before == 0 { // only the height of its lines is known
		known, before = 1, 1
	}
	joined := map[int]bool{} // a row of these is one line
	for _, r := range "_¯—―" {
		if n, err := parsed.GlyphIndex(&b, r); err == nil {
			joined[int(n)] = true
		}
	}
	places := make([]place, count)
	for g := range count {
		if advance[g] == 0 { // any other sign, by as much as the letters
			advance[g] = old(g) * known / before
		}
		if old(g) == 0 { // an accent, which letters have as a part
			places[g].by = float64(known) / float64(before)
			continue
		}
		// An I with serifs is twice as wide as one without: its bar must not get
		// twice as thick, so the rest is left empty on both sides.
		p := place{by: float64(advance[g]) / float64(old(g))}
		if most := 1.1 * float64(known) / float64(before); p.by > most && !joined[g] {
			p.by = most
		}
		p.at = (float64(advance[g]) - p.by*float64(old(g))) / 2
		places[g] = p
	}
	hmtx, glyf, loca := []byte{}, []byte{}, []byte{0, 0, 0, 0}
	long := be(t["head"], 50) == 1
	start := func(g int) int {
		if long {
			return int(be32(t["loca"], 4*g))
		}
		return 2 * int(be(t["loca"], 2*g))
	}
	x := func(g, at int) int16 { return int16(be(t["glyf"], start(g)+at)) }
	for g := range count {
		from, to := start(g), start(g+1)
		left := 0
		if from >= 0 && from < to && to <= len(t["glyf"]) {
			glyph := t["glyf"][from:to]
			if box, ok := boxes[g]; ok {
				glyph = boxed(glyph, box)
			} else {
				glyph = stretched(glyph, g, places, func(g int) float64 { return (float64(x(g, 2)) + float64(x(g, 6))) / 2 })
			}
			glyf = append(glyf, glyph...)
			left = int(int16(be(glyph, 2)))
			for len(glyf)%4 != 0 {
				glyf = append(glyf, 0)
			}
		}
		loca = binary.BigEndian.AppendUint32(loca, uint32(len(glyf)))
		hmtx = binary.BigEndian.AppendUint16(hmtx, uint16(advance[g]))
		hmtx = binary.BigEndian.AppendUint16(hmtx, uint16(left))
	}
	out := map[string][]byte{"glyf": glyf, "loca": loca, "hmtx": hmtx, "cmap": t["cmap"], "maxp": t["maxp"],
		"name": nameTable(name), "post": append([]byte{0, 3, 0, 0}, t["post"][4:min(32, len(t["post"]))]...)}
	for _, name := range []string{"head", "hhea", "OS/2"} {
		out[name] = slices.Clone(t[name])
	}
	if len(out["head"]) < 54 || len(out["hhea"]) < 36 || len(out["OS/2"]) < 78 {
		return nil
	}
	binary.BigEndian.PutUint16(out["head"][50:], 1)
	binary.BigEndian.PutUint16(out["hhea"][34:], uint16(count))
	if os2 := out["OS/2"]; len(os2) >= 96 {
		binary.BigEndian.PutUint16(os2, 4) // the first where the flag for the typo lines counts
	}
	for i, place := range lineTables {
		v := scale(m.lines[i])
		if i == len(lineTables)-1 {
			v = int(be(out[place.table], place.at))&^useTypo | m.lines[i]&useTypo
		}
		binary.BigEndian.PutUint16(out[place.table][place.at:], uint16(v))
	}
	if table := m.kernTable(parsed, scale); table != nil {
		out["kern"] = table
	}
	return fontFile(out)
}

// kernTable is a table of class pairs, format 2; nil when no pairs are known.
func (m measured) kernTable(font *sfnt.Font, scale func(int) int) []byte {
	if len(m.first) != len(alphabet()) || len(m.second) != len(m.first) {
		return nil
	}
	rows, columns := slices.Max(m.first)+1, slices.Max(m.second)+1
	glyphs := [2]map[int]int{{}, {}}
	last := 0
	var b sfnt.Buffer
	for i, r := range alphabet() {
		if g, err := font.GlyphIndex(&b, r); err == nil && g > 0 {
			glyphs[0][int(g)], glyphs[1][int(g)] = m.first[i], m.second[i]
			last = max(last, int(g))
		}
	}
	const head = 14
	array := head + 2*(4+2*(last+1))
	size := array + 2*rows*columns
	if len(m.kern) != rows*columns || size > 0xFFFF {
		return nil
	}
	var t []byte
	for _, v := range []int{0, 1, 0, size, 2<<8 | 1, 2 * columns, head, head + 4 + 2*(last+1), array} {
		t = binary.BigEndian.AppendUint16(t, uint16(v))
	}
	for side := range 2 {
		t = binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(t, 0), uint16(last+1))
		for g := range last + 1 {
			v := 2 * glyphs[side][g]
			if side == 0 {
				v = array + v*columns
			}
			t = binary.BigEndian.AppendUint16(t, uint16(v))
		}
	}
	for _, v := range m.kern {
		if v < 0 {
			v = -scale(-v)
		} else {
			v = scale(v)
		}
		t = binary.BigEndian.AppendUint16(t, uint16(v))
	}
	return t
}

// place is where a letter goes: made wider by the first, then moved.
type place struct{ by, at float64 }

func (p place) of(x float64) float64 { return p.at + p.by*x }

// stretched puts glyph g in its place. Its parts, such as the accents, are
// glyphs with places of their own: middle tells where theirs was.
func stretched(glyph []byte, g int, places []place, middle func(int) float64) []byte {
	whole := parts(glyph)
	if whole == nil {
		return moved(glyph, func(x int) int { return int(math.Round(places[g].of(float64(x)))) }, func(y int) int { return y })
	}
	out := slices.Clone(glyph[:10])
	for _, at := range []int{2, 6} {
		binary.BigEndian.PutUint16(out[at:], uint16(int(math.Round(places[g].of(float64(int16(be(glyph, at))))))))
	}
	for _, part := range whole {
		flags, rest := be(part, 0)&^0x100, part[6:] // no hints follow
		dx, dy := int(int8(part[4])), int(int8(part[5]))
		if flags&1 != 0 {
			dx, dy, rest = int(int16(be(part, 4))), int(int16(be(part, 6))), part[8:]
		}
		n := int(be(part, 2))
		if flags&2 == 0 || n >= len(places) { // glued to points, not moved
			part = slices.Clone(part)
			binary.BigEndian.PutUint16(part, flags)
			out = append(out, part...)
			continue
		}
		m := middle(n)
		dx = int(math.Round(places[g].of(float64(dx)+m) - places[n].of(m)))
		for _, v := range []int{int(flags | 1), n, dx, dy} {
			out = binary.BigEndian.AppendUint16(out, uint16(v))
		}
		out = append(out, rest...)
	}
	return out
}

// moved puts every point of a glyph without parts elsewhere. Its hints go, they
// are for the old shape.
func moved(glyph []byte, x, y func(int) int) []byte {
	if len(glyph) < 10 {
		return glyph
	}
	out := slices.Clone(glyph[:10])
	for i, move := range []func(int) int{x, y, x, y} {
		at := 2 + 2*i
		binary.BigEndian.PutUint16(out[at:], uint16(move(int(int16(be(glyph, at))))))
	}
	outlines := int(int16(be(glyph, 0)))
	at := 10 + 2*outlines
	if outlines <= 0 || at+2 > len(glyph) {
		return glyph
	}
	points := int(be(glyph, at-2)) + 1
	out = append(append(out, glyph[10:at]...), 0, 0)
	at += 2 + int(be(glyph, at))
	var flags []byte
	for len(flags) < points {
		if at >= len(glyph) {
			return glyph
		}
		flag := glyph[at]
		at++
		flags = append(flags, flag&^8)
		if flag&8 != 0 && at < len(glyph) {
			for range glyph[at] {
				flags = append(flags, flag&^8)
			}
			at++
		}
	}
	flags = flags[:points]
	var places []byte
	for axis, move := range []func(int) int{x, y} {
		short, same := byte(2)<<axis, byte(16)<<axis
		was, now := 0, 0
		for i, flag := range flags {
			switch {
			case flag&short != 0:
				if at >= len(glyph) {
					return glyph
				}
				if d := int(glyph[at]); flag&same != 0 {
					was += d
				} else {
					was -= d
				}
				at++
			case flag&same == 0:
				was += int(int16(be(glyph, at)))
				at += 2
			}
			d := move(was) - now
			now += d
			flag &^= short | same
			switch {
			case d == 0:
				flag |= same
			case d > 0 && d < 256:
				flag |= short | same
				places = append(places, byte(d))
			case d < 0 && d > -256:
				flag |= short
				places = append(places, byte(-d))
			default:
				places = binary.BigEndian.AppendUint16(places, uint16(d))
			}
			flags[i] = flag
		}
	}
	if at > len(glyph) {
		return glyph
	}
	return slices.Concat(out, flags, places)
}

// boxed fits a glyph into a box: left, bottom, right, top.
func boxed(glyph []byte, box [4]int) []byte {
	if len(glyph) < 10 || be(glyph, 0) > 0x7FFF {
		return glyph
	}
	along := func(axis int) func(int) int {
		from, to := int(int16(be(glyph, 2+2*axis))), int(int16(be(glyph, 6+2*axis)))
		size := max(to-from, 1)
		return func(v int) int {
			return box[axis] + int(math.Round(float64((v-from)*(box[axis+2]-box[axis]))/float64(size)))
		}
	}
	return moved(glyph, along(0), along(1))
}

func nameTable(f face) []byte {
	style := map[face]string{{"", false, false}: "Regular", {"", true, false}: "Bold", {"", false, true}: "Italic", {"", true, true}: "Bold Italic"}[face{"", f.bold, f.italic}]
	full := "Stand-in for " + f.family + " " + style
	texts := []struct {
		id   uint16
		text string
	}{{1, f.family}, {2, style}, {4, full}, {6, strings.ReplaceAll(full, " ", "-")}}
	head := binary.BigEndian.AppendUint16([]byte{0, 0, 0, byte(len(texts))}, uint16(6+12*len(texts)))
	var words []byte
	for _, t := range texts {
		for _, v := range []uint16{3, 1, 0x409, t.id, uint16(2 * len(t.text)), uint16(len(words))} {
			head = binary.BigEndian.AppendUint16(head, v)
		}
		for _, c := range []byte(t.text) { // all of them are ASCII
			words = append(words, 0, c)
		}
	}
	return append(head, words...)
}

func fontFile(tables map[string][]byte) []byte {
	var names []string
	for name := range tables {
		names = append(names, name)
	}
	slices.Sort(names)
	head := binary.BigEndian.AppendUint16([]byte{0, 1, 0, 0}, uint16(len(names)))
	head = append(head, 0, 128, 0, 3, 0, 48) // to look a table up faster; nobody does
	var body []byte
	for _, name := range names {
		head = append(head, name...)
		for _, v := range []int{0, 12 + 16*len(names) + len(body), len(tables[name])} {
			head = binary.BigEndian.AppendUint32(head, uint32(v))
		}
		body = append(body, tables[name]...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	return append(head, body...)
}
