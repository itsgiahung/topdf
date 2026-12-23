package msppt

import (
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// flag is a yes or no that the file may leave unsaid.
type flag int8

const (
	unknown flag = -1
	off     flag = 0
	on      flag = 1
)

func onOff(v bool) flag {
	if v {
		return on
	}
	return off
}

// num is a number that the file may leave out, which is not the same as zero.
type num struct {
	v  int
	ok bool
}

func some(v int) num { return num{v: v, ok: true} }

func (n num) get(d int) int {
	if n.ok {
		return n.v
	}
	return d
}

// run is a stretch of text with one look.
type run struct {
	text                    string
	bold, italic, underline flag
	size                    int // points
	color, face             string
	raise                   int // baseline, in thousandths of a percent
	pp9                     int // which numbering of StyleTextProp9 applies
}

// para is the look of a paragraph.
type para struct {
	align, char, face, color string
	bullet                   flag
	size, left, indent       num
	line, before, after      num
}

// masterStyle is the look a master gives to one level of text.
type masterStyle struct {
	run  run
	para para
}

// tab is a stop of a ruler.
type tab struct {
	pos   int
	align string
}

// rule gives, by level of text, where a paragraph starts and where its first
// line differs.
type rule struct{ left, indent num }

// textContent is the text of a shape, with looks for every run and paragraph.
type textContent struct {
	text                                   string
	runs                                   []run
	aligns                                 []string
	bullets                                []bool
	levels                                 []int
	chars, faces, colors                   []string
	sizes                                  []num
	colorsOwn, sizesOwn                    []bool
	lefts, indents, lines, befores, afters []num
	textType                               int
	tabSize                                num
	tabs                                   []tab
	pp9                                    []int    // by paragraph, the entry of numbers it takes
	numbers                                []string // attributes of buAutoNum, "" for marks
}

var paraSizes = [][2]int{{0xF, 2}, {0x80, 2}, {0x10, 2}, {0x40, 2}, {0x20, 4},
	{0x800, 2}, {0x1000, 2}, {0x2000, 2}, {0x4000, 2}, {0x100, 2}, {0x400, 2}, {0x8000, 2}}

var alignNames = map[int]string{0: "l", 1: "ctr", 2: "r", 3: "just", 4: "dist"}

// text gives the words of a text record; ok is false for any other record.
func (p *ppt) text(r record) (string, bool) {
	switch r.typ {
	case rtTextChars:
		words := []rune(cfb.UTF16(r.body))
		for i, c := range words {
			switch c {
			case 0xF030:
				words[i] = '0'
			case 0xF03D:
				words[i] = '='
			case 0xF03E:
				words[i] = '>'
			case 0xF044:
				words[i] = 'Δ'
			case 0xF072:
				words[i] = 'ρ'
			case 0xF073:
				words[i] = 'σ'
			case 0xF0AE:
				words[i] = '→'
			case 0xF0B3:
				words[i] = '≥'
			case 0xF0BB:
				words[i] = '≈'
			case 0xF0BC:
				words[i] = '…'
			case 0xF0DE:
				words[i] = '⇒'
			}
		}
		return strings.TrimRight(string(words), "\x00"), true
	case rtTextBytes:
		// Each byte is the low half of a UTF-16 unit, not a code page.
		words := make([]rune, len(r.body))
		for i, b := range r.body {
			words[i] = rune(b)
		}
		return strings.TrimRight(string(words), "\x00"), true
	}
	return "", false
}

// textColor reads a colour as the text records keep it.
func (p *ppt) textColor(v int) string {
	high := v >> 24
	if high == 0xFE {
		return hex(v&0xFF, v>>8&0xFF, v>>16&0xFF)
	}
	if v&0xFFFFFF == 0 && high < len(p.scheme) {
		return p.scheme[high]
	}
	return p.officeColor(some(v))
}

// officeColor reads a colour as the drawing records keep it, "" for none.
func (p *ppt) officeColor(c num) string {
	if !c.ok {
		return ""
	}
	v := c.v
	if v&0x08000000 != 0 {
		if i := v & 0xFF; i < len(p.scheme) {
			return p.scheme[i]
		}
		return ""
	}
	if v&0x17000000 != 0 {
		return ""
	}
	return hex(v&0xFF, v>>8&0xFF, v>>16&0xFF)
}

func hex(r, g, b int) string {
	return string([]byte{"0123456789ABCDEF"[r>>4], "0123456789ABCDEF"[r&15], "0123456789ABCDEF"[g>>4], "0123456789ABCDEF"[g&15], "0123456789ABCDEF"[b>>4], "0123456789ABCDEF"[b&15]})
}

// paraProps reads the look of a paragraph and where the next one starts.
func (p *ppt) paraProps(body []byte, at, mask int) (int, para) {
	var q para
	for _, s := range paraSizes {
		if mask&s[0] == 0 {
			continue
		}
		if at > len(body)-s[1] {
			return len(body), q
		}
		v, raw := cfb.U32(body, at), []byte(nil)
		if s[1] == 2 {
			v, raw = cfb.I16(body, at), cfb.Cut(body, at, 2)
		}
		switch s[0] {
		case 0xF:
			q.bullet = onOff(v&1 != 0)
		case 0x80:
			if c := cfb.U16(raw, 0); c != 0 {
				q.char = string(rune(c))
			}
		case 0x10:
			if v >= 0 && v < len(p.fonts) {
				q.face = p.fonts[v]
			}
		case 0x40:
			q.size = num{v, true}
		case 0x20:
			q.color = p.textColor(v)
		case 0x800:
			q.align = alignNames[v]
		case 0x100:
			q.left = num{v, true}
		case 0x400:
			q.indent = num{v, true}
		case 0x1000:
			q.line = num{v, true}
		case 0x2000:
			q.before = num{v, true}
		case 0x4000:
			q.after = num{v, true}
		}
		at += s[1]
	}
	if mask&0x100000 != 0 {
		if at > len(body)-2 {
			return len(body), q
		}
		at += min(2+cfb.U16(body, at)*4, len(body)-at)
	}
	for _, bit := range []int{0x10000, 0xE0000, 0x200000} {
		if mask&bit != 0 {
			at = min(at+2, len(body))
		}
	}
	return at, q
}

// charStyle reads the look of a run and where the next one starts.
func (p *ppt) charStyle(body []byte, at, mask int) (int, run) {
	var r run
	if mask&0xFFFF != 0 {
		if at > len(body)-2 {
			return len(body), run{}
		}
		flags := cfb.U16(body, at)
		at += 2
		if mask&1 != 0 {
			r.bold = onOff(flags&1 != 0)
		}
		if mask&2 != 0 {
			r.italic = onOff(flags&2 != 0)
		}
		if mask&4 != 0 {
			r.underline = onOff(flags&4 != 0)
		}
		if mask&0x3C00 != 0 {
			r.pp9 = flags >> 10 & 0xF
		}
	}
	face := -1
	for _, bit := range []int{0x10000, 0x200000, 0x400000, 0x800000} {
		if mask&bit == 0 {
			continue
		}
		if at > len(body)-2 {
			return len(body), run{}
		}
		if bit == 0x10000 {
			face = cfb.U16(body, at)
		}
		at += 2
	}
	if mask&0x20000 != 0 && at+2 <= len(body) {
		r.size = cfb.U16(body, at)
		at += 2
	}
	if mask&0x40000 != 0 && at+4 <= len(body) {
		r.color = p.textColor(cfb.U32(body, at))
		at += 4
	}
	if mask&0x80000 != 0 && at+2 <= len(body) {
		r.raise = cfb.I16(body, at)
		at += 2
	}
	if face >= 0 && face < len(p.fonts) {
		r.face = p.fonts[face]
	}
	return at, r
}

// mergeStyle puts the looks a slide gives over those of the master.
func mergeStyle(text string, own run, master *run) run {
	own.text = text
	if master == nil {
		return own
	}
	if own.bold == unknown {
		own.bold = master.bold
	}
	if own.italic == unknown {
		own.italic = master.italic
	}
	if own.underline == unknown {
		own.underline = master.underline
	}
	if own.size == 0 {
		own.size = master.size
	}
	if own.color == "" {
		own.color = master.color
	}
	if own.face == "" {
		own.face = master.face
	}
	if own.raise == 0 {
		own.raise = master.raise
	}
	return own
}

// over puts one level of a master's text style over another.
func (m masterStyle) over(old masterStyle) masterStyle {
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	pickNum := func(a, b num) num {
		if a.ok {
			return a
		}
		return b
	}
	bullet := m.para.bullet
	if bullet == unknown {
		bullet = old.para.bullet
	}
	return masterStyle{run: mergeStyle("", m.run, &old.run), para: para{
		align: pick(m.para.align, old.para.align), bullet: bullet, char: pick(m.para.char, old.para.char),
		face: pick(m.para.face, old.para.face), color: pick(m.para.color, old.para.color),
		size: pickNum(m.para.size, old.para.size), left: pickNum(m.para.left, old.para.left),
		indent: pickNum(m.para.indent, old.para.indent), line: pickNum(m.para.line, old.para.line),
		before: pickNum(m.para.before, old.para.before), after: pickNum(m.para.after, old.para.after),
	}}
}

// masterAt gives the look a master's text styles come to at one level.
func masterAt(list []masterStyle, level int) *masterStyle {
	if len(list) == 0 {
		return nil
	}
	m := list[0]
	for _, next := range list[1 : min(level, len(list)-1)+1] {
		m = next.over(m)
	}
	return &m
}

// parseRuler reads the margins and tab stops of a ruler.
func parseRuler(body []byte) ([5]rule, num, []tab) {
	var margins [5]rule
	var tabSize num
	var tabs []tab
	if len(body) < 4 {
		return margins, tabSize, tabs
	}
	mask, at := cfb.U32(body, 0), 4
	short := func() bool {
		if at > len(body)-2 {
			at = len(body)
			return false
		}
		at += 2
		return true
	}
	if mask&0x2 != 0 && !short() {
		return margins, tabSize, tabs
	}
	if mask&0x1 != 0 {
		if at > len(body)-2 {
			return margins, tabSize, tabs
		}
		tabSize = some(cfb.I16(body, at))
		at += 2
	}
	if mask&0x4 != 0 {
		if at > len(body)-2 {
			return margins, tabSize, tabs
		}
		count := cfb.U16(body, at)
		at += 2
		for range count {
			if at > len(body)-4 {
				at = len(body)
				break
			}
			align := map[int]string{0: "l", 1: "ctr", 2: "r", 3: "dec"}[cfb.U16(body, at+2)]
			if align == "" {
				align = "l"
			}
			tabs = append(tabs, tab{cfb.I16(body, at), align})
			at += 4
		}
	}
	for level := range 5 {
		if mask&(1<<(3+level)) != 0 {
			if at > len(body)-2 {
				break
			}
			margins[level].left = some(cfb.I16(body, at))
			at += 2
		}
		if mask&(1<<(8+level)) != 0 {
			if at > len(body)-2 {
				break
			}
			margins[level].indent = some(cfb.I16(body, at))
			at += 2
		}
	}
	return margins, tabSize, tabs
}

type paraRun struct {
	from, to int
	level    int
	look     para
}

type charRun struct {
	from, to int
	look     run
}

// styleText spreads the looks of a StyleTextPropAtom over its text.
func (p *ppt) styleText(text string, style []byte, masters []masterStyle, textType int, ruler [5]rule, tabSize num, tabs []tab) textContent {
	words := utf16.Encode([]rune(text)) // what the runs count
	var paragraphs []paraRun
	at, handled := 0, 0
	for at <= len(style)-10 && handled < len(words)+1 {
		count := cfb.U32(style, at)
		level := min(max(0, cfb.I16(style, at+4)), 4)
		mask := cfb.U32(style, at+6)
		next, look := p.paraProps(style, at+10, mask)
		at = next
		if count == 0 {
			break
		}
		paragraphs = append(paragraphs, paraRun{handled, handled + count, level, look})
		handled += count
	}
	var chars []charRun
	handled = 0
	wrap, last := 0, 0
	for at <= len(style)-8 && handled < len(words)+1 {
		count, mask := cfb.U32(style, at), cfb.U32(style, at+4)
		at += 8
		if count == 0 {
			break
		}
		next, look := p.charStyle(style, at, mask)
		at = next
		// pp9rt has four bits: it starts over after sixteen entries.
		if mask&0x3C00 != 0 {
			if look.pp9 < last {
				wrap += 16
			}
			last = look.pp9
			look.pp9 += wrap
		}
		if end := min(handled+count, len(words)); end > handled {
			chars = append(chars, charRun{handled, end, look})
		}
		handled += count
	}
	p.spend(len(words) + len(paragraphs) + len(chars))

	var bounds []int
	for _, r := range paragraphs {
		bounds = append(bounds, max(0, min(len(words), r.from)), max(0, min(len(words), r.to)))
	}
	for _, r := range chars {
		bounds = append(bounds, r.from, r.to)
	}
	bounds = append(bounds, 0, len(words))
	// A small set of edges, in order: the text of each run is a slice of them.
	at1, out := 0, textContent{text: text, textType: textType, tabSize: tabSize, tabs: tabs}
	edges := sortedUnique(bounds)
	out.runs = make([]run, 0, len(edges))
	for _, edge := range edges {
		if edge <= at1 {
			continue
		}
		var master *masterStyle
		level := 0
		for i := range paragraphs {
			if paragraphs[i].from <= at1 && at1 < paragraphs[i].to {
				level = paragraphs[i].level
				break
			}
		}
		master = masterAt(masters, level)
		var own run
		for _, r := range chars {
			if r.from <= at1 && at1 < r.to {
				own = r.look
				break
			}
		}
		var base *run
		if master != nil {
			base = &master.run
		}
		out.runs = append(out.runs, mergeStyle(string(utf16.Decode(words[at1:edge])), own, base))
		at1 = edge
	}

	start := 0
	for _, paragraph := range strings.Split(text, "\r") {
		var own *paraRun
		for i := range paragraphs {
			if paragraphs[i].from <= start && start < paragraphs[i].to {
				own = &paragraphs[i]
				break
			}
		}
		level := 0
		var look para
		if own != nil {
			level, look = own.level, own.look
		}
		master := masterAt(masters, level)
		var masterPara para
		if master != nil {
			masterPara = master.para
		}
		var levelRule rule
		if level < len(ruler) {
			levelRule = ruler[level]
		}
		pick := func(a, b string) string {
			if a != "" {
				return a
			}
			return b
		}
		bullet := false
		if look.bullet != unknown {
			bullet = look.bullet == on
		} else if masterPara.bullet != unknown {
			bullet = masterPara.bullet == on
		}
		pickNum := func(a, b num) num {
			if a.ok {
				return a
			}
			return b
		}
		entry := 0
		for _, r := range chars {
			if r.from <= start && start < r.to {
				entry = r.look.pp9
				break
			}
		}
		out.pp9 = append(out.pp9, entry)
		out.aligns = append(out.aligns, pick(look.align, masterPara.align))
		out.bullets = append(out.bullets, bullet)
		out.levels = append(out.levels, level)
		out.chars = append(out.chars, pick(look.char, masterPara.char))
		out.faces = append(out.faces, pick(look.face, masterPara.face))
		out.colors = append(out.colors, pick(look.color, masterPara.color))
		out.sizes = append(out.sizes, pickNum(look.size, masterPara.size))
		out.colorsOwn = append(out.colorsOwn, look.color != "")
		out.sizesOwn = append(out.sizesOwn, look.size.ok)
		out.lefts = append(out.lefts, pickNum(pickNum(look.left, levelRule.left), masterPara.left))
		out.indents = append(out.indents, pickNum(pickNum(look.indent, levelRule.indent), masterPara.indent))
		out.lines = append(out.lines, pickNum(look.line, masterPara.line))
		out.befores = append(out.befores, pickNum(look.before, masterPara.before))
		out.afters = append(out.afters, pickNum(look.after, masterPara.after))
		start += len(utf16.Encode([]rune(paragraph))) + 1
	}
	return out
}

func sortedUnique(numbers []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, n := range numbers {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
