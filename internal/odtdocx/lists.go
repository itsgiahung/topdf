package odtdocx

import (
	"fmt"
	"strconv"
	"strings"
)

// levelStyle is one level of a list.
type levelStyle struct {
	bullet  string // the mark of a bullet level; "" for numbers
	format  string // style:num-format
	numFmt  string // loext:num-list-format, with %1% for a level
	prefix  string
	suffix  string
	display int
	start   int
	follow  string  // text:label-followed-by
	tab     float64 // where the text after the mark starts, or 0
	left    float64
	first   float64
	add     bool  // the indent adds to that of the paragraph
	looks   *node // style:text-properties of the mark
	style   string
}

type listState struct {
	style  string
	counts [10]int
	levels []levelStyle
}

// list writes a list. Every item gets its mark as text, so no numbering part
// of Word is needed.
func (d *doc) list(n *node) error {
	name := n.a("text:style-name")
	old, level := d.lst, d.level
	switch {
	case level > 0 && (name == "" || name == old.style): // the same list, one level in
	case level > 0:
		d.lst = &listState{style: name, counts: old.counts, levels: d.listLevels(name)}
	default:
		if st := d.known["#"+n.a("text:continue-list")]; st != nil {
			d.lst = st
		} else if st := d.known[name]; st != nil && n.a("text:continue-numbering") == "true" {
			d.lst = st
		} else {
			d.lst = &listState{style: name, levels: d.listLevels(name)}
			for i, l := range d.lst.levels {
				d.lst.counts[i] = l.start - 1
			}
		}
		d.known[name] = d.lst
		if id := n.a("xml:id"); id != "" {
			d.known["#"+id] = d.lst
		}
	}
	d.level = min(level+1, 10)
	defer func() { d.lst, d.level, d.marked = old, level, false }()
	for _, item := range n.kids {
		if item.name != "list-item" && item.name != "list-header" {
			continue
		}
		if err := d.tick(); err != nil {
			return err
		}
		if v := item.a("text:start-value"); v != "" {
			d.lst.counts[d.level-1] = num(v, 1) - 1
		}
		d.marked = item.name == "list-item"
		if err := d.blocks(item); err != nil {
			return err
		}
	}
	return nil
}

// label is what a list or an outline does to a paragraph.
type label struct {
	levelStyle
	text string
}

// label counts the paragraph n of a list or an outline. It is nil for one that
// is in neither.
func (d *doc) label(n *node) *label {
	if d.lst != nil {
		if d.lst.style == "" {
			for _, s := range d.chain("paragraph", n.a("text:style-name")) {
				if name := s.a("style:list-style-name"); name != "" {
					d.lst.style, d.lst.levels = name, d.listLevels(name)
				}
			}
		}
		l := &label{levelStyle: d.lst.levels[d.level-1]}
		if d.marked {
			l.text = d.lst.next(d.level)
		} else {
			l.first = 0
		}
		d.marked = false
		return l
	}
	at := num(n.a("text:outline-level"), 0)
	if n.name != "h" || d.heads == nil || at < 1 || at > 10 || n.a("text:is-list-header") == "true" {
		return nil
	}
	if l := d.heads.levels[at-1]; l.format == "" && l.bullet == "" {
		return nil
	} else {
		return &label{levelStyle: l, text: d.heads.next(at)}
	}
}

// ownIndent says whether a paragraph sets its indent itself, which then counts
// more than that of its list.
func (d *doc) ownIndent(n *node) bool {
	name := n.a("text:style-name")
	for range 24 {
		s := d.styles["paragraph\x00"+name]
		if s == nil {
			return false
		}
		list := s.node.a("style:list-style-name") != ""
		if (s.auto || list) && s.node.kid("paragraph-properties").a("fo:margin-left") != "" {
			return true
		}
		if !s.auto || list {
			return false
		}
		name = s.parent
	}
	return false
}

// next counts one more at a level and gives the mark.
func (s *listState) next(level int) string {
	for i := range level - 1 {
		s.counts[i] = max(s.counts[i], s.levels[i].start)
	}
	s.counts[level-1]++
	for i := level; i < 10; i++ {
		s.counts[i] = s.levels[i].start - 1
	}
	ls := s.levels[level-1]
	if ls.bullet != "" {
		return ls.bullet
	}
	if ls.numFmt != "" {
		var pairs []string
		for i, l := range s.levels {
			pairs = append(pairs, "%"+strconv.Itoa(i+1)+"%", formatNum(s.counts[i], l.format))
		}
		return strings.NewReplacer(pairs...).Replace(ls.numFmt)
	}
	var parts []string
	for i := max(0, level-ls.display); i < level; i++ {
		if t := formatNum(s.counts[i], s.levels[i].format); t != "" {
			parts = append(parts, t)
		}
	}
	return ls.prefix + strings.Join(parts, ".") + ls.suffix
}

// listLevels gives the ten levels of a list style.
func (d *doc) listLevels(name string) []levelStyle {
	if s := d.styles["list\x00"+name]; s != nil {
		return d.readLevels(s.node)
	}
	return d.readLevels(&node{})
}

// readLevels reads the levels of a list or an outline. One that the file
// leaves out has a plain bullet.
func (d *doc) readLevels(style *node) []levelStyle {
	levels := make([]levelStyle, 10)
	for i := range levels {
		levels[i] = levelStyle{bullet: "\u2022", display: 1, start: 1, left: float64(i+1) * 18, first: -18}
	}
	for _, k := range style.kids {
		i := num(k.a("text:level"), 0) - 1
		if !strings.HasPrefix(k.name, "list-level-style-") && k.name != "outline-level-style" || i < 0 || i > 9 {
			continue
		}
		ls := levelStyle{
			format:  k.a("style:num-format"),
			numFmt:  k.a("loext:num-list-format"),
			prefix:  k.a("style:num-prefix"),
			suffix:  k.a("style:num-suffix"),
			display: min(max(num(k.a("text:display-levels"), 1), 1), 10),
			start:   max(num(k.a("text:start-value"), 1), 0),
			looks:   k.kid("text-properties"),
			style:   k.a("text:style-name"),
		}
		if len(ls.numFmt) > 200 || len(ls.prefix) > 200 || len(ls.suffix) > 200 {
			ls.numFmt, ls.prefix, ls.suffix = "", "", "."
		}
		if k.name == "list-level-style-bullet" {
			c := &chp{}
			d.applyTP(c, ls.looks)
			ls.bullet = bulletChar(k.a("text:bullet-char"), c.font)
			if symbols(c.font) && []rune(ls.bullet)[0] < 0xE000 {
				ls.looks = nil // the mark is not one of that font
			}
		} else if k.name == "list-level-style-image" {
			ls.bullet = "\u2022"
		}
		props := k.kid("list-level-properties")
		if al := props.kid("list-level-label-alignment"); al != nil {
			ls.left, _ = length(al.a("fo:margin-left"))
			ls.first, _ = length(al.a("fo:text-indent"))
			ls.tab, _ = length(al.a("text:list-tab-stop-position"))
			ls.follow = al.a("text:label-followed-by")
		} else if props != nil {
			space, _ := length(props.a("text:space-before"))
			width, _ := length(props.a("text:min-label-width"))
			ls.left, ls.first, ls.add = space+width, -width, true
		}
		levels[i] = ls
	}
	return levels
}

// bulletChar reads the mark of a bullet level. A letter of the private area
// shows only in its own font, so any other font gets the closest common one.
func bulletChar(v, font string) string {
	r := []rune(v)
	switch {
	case len(r) == 0 || r[0] < ' ':
		return "\u2022"
	case r[0] >= 0xE000 && r[0] <= 0xF8FF:
		if symbols(font) && r[0] != 0xF0B7 && r[0] != 0xF0A7 { // the plain marks look better in any other
			return string(r[0])
		}
		switch r[0] {
		case 0xF0A7, 0xF0A8:
			return "\u25AA"
		case 0xF0FC:
			return "\u2713"
		case 0xF0E0:
			return "\u2192"
		}
		return "\u2022"
	}
	return string(r[0])
}

// symbols says whether the letters of a font are pictures that the renderer knows.
func symbols(font string) bool {
	return font == "Symbol" || strings.HasPrefix(font, "Wingdings")
}

// formatNum writes a counter in the format of its level.
func formatNum(n int, format string) string {
	if n < 0 {
		return ""
	}
	switch format {
	case "", "none":
		return ""
	case "i":
		return strings.ToLower(roman(n))
	case "I":
		return roman(n)
	case "a":
		return strings.ToLower(alpha(n))
	case "A":
		return alpha(n)
	}
	if len(format) > 1 && format[0] == '0' { // "01"
		return fmt.Sprintf("%0*d", min(len(format), 9), n)
	}
	return strconv.Itoa(n)
}

func alpha(n int) string {
	if n < 1 {
		return ""
	}
	out := ""
	for n > 0 {
		n--
		out = string(rune('a'+n%26)) + out
		n /= 26
	}
	return out
}

func roman(n int) string {
	if n < 1 || n > 3999 {
		return strconv.Itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}
