package msdoc

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/itsgiahung/topdf/internal/cfb"
)

type block struct {
	from, to int // without the mark at the end
	mark     rune
	look     *para
	depth    int
}

// blocks writes the paragraphs and tables between two characters.
func (d *doc) blocks(from, to int) string {
	from, to = max(from, 0), min(to, len(d.text))
	d.spend(max(0, to-from) * 8)
	if d.out.nested > 4 {
		return "<w:p/>"
	}
	d.out.nested++
	defer func() { d.out.nested-- }()
	var list []block
	for start, at := from, from; at < to; at++ {
		r := d.text[at]
		if r != '\r' && r != 7 && !(r == 12 && at == to-1) && at != to-1 {
			continue
		}
		b := block{from: start, to: at, mark: r, look: &d.paras[d.paraIndex(at)].look}
		if at == to-1 && r != '\r' && r != 7 && r != 12 {
			b.to = to
		}
		if b.look.inTable {
			b.depth = min(max(1, b.look.depth), 8)
		}
		list = append(list, b)
		start = at + 1
	}
	if out := d.group(list, 0); out != "" {
		return out
	}
	return "<w:p/>"
}

func (d *doc) group(list []block, depth int) string {
	var b strings.Builder
	for i := 0; i < len(list); {
		if list[i].depth <= depth {
			p := list[i]
			mark := d.runs[d.runIndex(min(p.to, len(d.text)-1))].look
			look := *p.look
			if look.tight { // no space between paragraphs of one style
				same := func(j int) bool { return j >= 0 && j < len(list) && list[j].look.style == look.style }
				if same(i - 1) {
					look.before, look.autoBefore = 0, false
				}
				if same(i + 1) {
					look.after, look.autoAfter = 0, false
				}
			}
			b.WriteString("<w:p>" + look.xml(d, mark.xml(d)) + d.words(p.from, p.to) + "</w:p>")
			i++
			continue
		}
		end := i
		for end < len(list) && list[end].depth > depth {
			end++
		}
		b.WriteString(d.tableXML(list[i:end], depth+1))
		i = end
	}
	return b.String()
}

// words writes the text of one paragraph.
func (d *doc) words(from, to int) string {
	o := &d.out
	var b strings.Builder
	for i := d.runIndex(from); from < to; i++ {
		end := to
		if i+1 < len(d.runs) {
			end = min(end, d.runs[i+1].from)
		}
		if end <= from {
			continue
		}
		look := d.runs[i].look
		open := "<w:r>" + look.xml(d)
		var text strings.Builder
		flush := func() {
			if text.Len() > 0 {
				b.WriteString(open + `<w:t xml:space="preserve">` + escape(text.String()) + "</w:t></w:r>")
				text.Reset()
			}
		}
		put := func(xml string) {
			flush()
			if xml != "" {
				b.WriteString(open + xml + "</w:r>")
			}
		}
		for ; from < end; from++ {
			r := d.text[from]
			switch r {
			case 0x13:
				f := field{instruction: true}
				code := ""
				for at := from + 1; at < min(from+200, len(d.text)) && d.text[at] > 0x15; at++ {
					code += string(d.text[at])
				}
				if words := strings.Fields(code); len(words) > 0 && !d.hidden() {
					name := strings.ToUpper(words[0])
					box := ""
					if name == "FORMCHECKBOX" {
						box = d.checkBox(from+1, from+200)
					}
					if f.shown = name == "PAGE" || name == "NUMPAGES" || box != ""; f.shown {
						put(`<w:fldChar w:fldCharType="begin">` + box + `</w:fldChar>`)
						put(`<w:instrText xml:space="preserve"> ` + name + ` </w:instrText>`)
						put(`<w:fldChar w:fldCharType="separate"/>`)
					}
				}
				o.fields = append(o.fields, f)
				continue
			case 0x14:
				if n := len(o.fields); n > 0 {
					o.fields[n-1].instruction = false
				}
				continue
			case 0x15:
				if n := len(o.fields); n > 0 {
					f := o.fields[n-1]
					o.fields = o.fields[:n-1]
					if f.shown {
						put(`<w:fldChar w:fldCharType="end"/>`)
					}
				}
				continue
			}
			if d.hidden() {
				continue
			}
			if look.symbol != "" && (look.special || r == '(') {
				put(look.symbol)
				continue
			}
			switch {
			case r == '\t':
				put("<w:tab/>")
			case r == 0x0B:
				put("<w:br/>")
			case r == 0x0C:
				put(`<w:br w:type="page"/>`)
			case r == 0x0E:
				put(`<w:br w:type="column"/>`)
			case r == 0x1E:
				put("<w:noBreakHyphen/>")
			case r == 0x1F:
				put("<w:softHyphen/>")
			case r == 1 && look.special && !look.data && !look.object:
				data, kind, width, height, cut := d.inline(look.picture)
				put(o.drawing(o.picture(data, kind, width, height, cut), width, height))
			case r == 8 && look.special:
				if a, ok := o.anchors[from]; ok {
					put(d.floating(a))
				}
			case r == 2 && look.special:
				if o.part == "footnotes" || o.part == "endnotes" {
					put("<w:" + strings.TrimSuffix(o.part, "s") + "Ref/>")
				} else {
					put(o.notes[from])
				}
			case r < 0x20: // the other marks print nothing
			case r >= 0xF020 && r <= 0xF0FF:
				put(fmt.Sprintf(`<w:sym w:font="%s" w:char="%04X"/>`, escape(d.fontName(look.font)), r))
			case utf16.IsSurrogate(r):
				if from+1 < end {
					text.WriteRune(utf16.DecodeRune(r, d.text[from+1]))
					from++
				}
			default:
				text.WriteRune(r)
			}
		}
		flush()
	}
	return b.String()
}

// checkBox reads the state of a check box of a form, which the file keeps in
// the data of a mark within the field's instruction.
func (d *doc) checkBox(from, to int) string {
	for at := from; at < min(to, len(d.text)) && d.text[at] != 0x14 && d.text[at] != 0x15; at++ {
		look := d.runs[d.runIndex(at)].look
		if d.text[at] != 1 || !look.data {
			continue
		}
		b := cfb.Cut(d.data, look.picture, cfb.U32(d.data, look.picture))
		b = b[min(cfb.U16(b, 4), len(b)):]
		bits := cfb.U16(b, 4)
		name := cfb.U16(b, 10)
		if uint32(cfb.U32(b, 0)) != 0xFFFFFFFF || bits&3 != 1 {
			break
		}
		state := bits >> 2 & 31
		if state == 25 { // never ticked or cleared: as it starts
			state = cfb.U16(b, 14+name*2)
		}
		size := "<w:sizeAuto/>"
		if bits>>10&1 != 0 {
			size = fmt.Sprintf(`<w:size w:val="%d"/>`, cfb.U16(b, 8))
		}
		return fmt.Sprintf(`<w:ffData><w:checkBox>%s<w:checked w:val="%d"/></w:checkBox></w:ffData>`, size, state&1)
	}
	return ""
}

func (d *doc) hidden() bool {
	return slices.ContainsFunc(d.out.fields, func(f field) bool { return f.instruction })
}
