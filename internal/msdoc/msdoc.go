// Package msdoc reads the documents of Word 97 to 2003 (.doc) and writes them as
// .docx, following Microsoft's published [MS-DOC] and [MS-ODRAW] descriptions.
//
// It keeps text, fonts, paragraphs, styles, lists, tables, sections, headers,
// footers, footnotes, pictures and text boxes. It leaves out drawn shapes,
// charts and other embedded objects except their preview, and PICT pictures.
package msdoc

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"golang.org/x/text/encoding/charmap"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// ErrPassword is returned for a file that needs a password.
var ErrPassword = errors.New("msdoc: the file has a password")

// maxText bounds the text: a crafted file can name the same bytes many times.
const maxText = 8 << 20

type run struct {
	from int // first character
	look char
}

type paraRun struct {
	from int
	look para
}

type style struct {
	kind         int
	paras, chars []byte
	base         int
}

type level struct {
	start, kind, align, follow int
	paras, chars               []byte
	text                       string
}

type doc struct {
	main, table, data []byte

	text  []rune
	runs  []run
	paras []paraRun

	fonts  []string
	faces  map[string]string // what the fonts look like, for a computer without them
	styles []style
	lists  map[int][]level // by list id
	uses   []listUse       // what paragraphs name, from 1

	font  int // where nothing names one
	deep  int
	work  int
	looks map[int]para // of whole styles
	out   writer
}

type listUse struct {
	id     int
	starts map[int]int
	levels map[int]level
}

// ToDocx converts a .doc file.
func ToDocx(file []byte) (docx []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			docx, err = nil, fmt.Errorf("%w: %v", cfb.ErrBroken, r)
		}
	}()
	parts, err := cfb.Streams(file)
	if err != nil {
		return nil, err
	}
	d := &doc{main: parts["worddocument"], data: parts["data"], lists: map[int][]level{}, looks: map[int]para{}}
	if len(d.main) < 154+93*8 || cfb.U16(d.main, 0) != 0xA5EC || cfb.U16(d.main, 2) < 0xC0 {
		return nil, cfb.ErrBroken
	}
	flags := cfb.U16(d.main, 10)
	if flags&0x100 != 0 {
		return nil, ErrPassword
	}
	d.table = parts["0table"]
	if flags&0x200 != 0 {
		d.table = parts["1table"]
	}
	d.readFonts()
	d.readStyles()
	d.readLists()
	if err := d.readText(); err != nil {
		return nil, err
	}
	return d.write()
}

// spend bounds the work on a crafted file, where a few bytes can ask for the same
// thing millions of times. A thousand real pages use a fifth of it.
func (d *doc) spend(n int) {
	if d.work += n; d.work > 1<<27 {
		panic("too much work")
	}
}

// part gives one of the tables the header of the file points to.
func (d *doc) part(n int) []byte {
	at := 154 + n*8
	return cfb.Cut(d.table, cfb.U32(d.main, at), cfb.U32(d.main, at+4))
}

func (d *doc) fontName(n int) string {
	if n >= 0 && n < len(d.fonts) {
		return d.fonts[n]
	}
	return ""
}

func (d *doc) readFonts() {
	list := d.part(15)
	at := 4
	for range cfb.U16(list, 0) {
		size := cfb.U8(list, at)
		entry := cfb.Cut(list, at+1, size)
		at += 1 + size
		name := ""
		if len(entry) > 39 {
			name, _, _ = strings.Cut(cfb.UTF16(entry[39:]), "\x00")
		}
		d.fonts = append(d.fonts, name)
		if name != "" {
			if d.faces == nil {
				d.faces = map[string]string{}
			}
			d.faces[name] = [8]string{"auto", "roman", "swiss", "modern", "auto", "auto", "auto", "auto"}[entry[0]>>4&7]
		}
	}
}

func (d *doc) readStyles() {
	list := d.part(1)
	head := cfb.Cut(list, 2, cfb.U16(list, 0))
	base := cfb.U16(head, 2)
	d.font = cfb.U16(head, 12)
	at := 2 + len(head)
	for range cfb.U16(head, 0) {
		size := cfb.U16(list, at)
		std := cfb.Cut(list, at+2, size)
		at += 2 + size
		s := style{base: 0xFFF}
		if len(std) >= 10 {
			s.kind, s.base = cfb.U16(std, 2)&15, cfb.U16(std, 2)>>4
			count := cfb.U16(std, 4) & 15
			pos := base + 2 + cfb.U16(std, base)*2 + 2
			var changes [][]byte
			for range count {
				pos += pos & 1
				n := cfb.U16(std, pos)
				changes = append(changes, cfb.Cut(std, pos+2, n))
				pos += 2 + n
			}
			switch {
			case s.kind == 1 && len(changes) >= 2:
				if len(changes[0]) >= 2 {
					s.paras = changes[0][2:]
				}
				s.chars = changes[1]
			case s.kind == 2 && len(changes) >= 1:
				s.chars = changes[0]
			}
		}
		d.styles = append(d.styles, s)
	}
}

// style gives style n with the changes of the styles it builds on before its own.
func (d *doc) style(n, depth int) style {
	if n < 0 || n >= len(d.styles) || depth > 10 {
		return style{}
	}
	s := d.styles[n]
	if s.base != 0xFFF && s.base != n {
		b := d.style(s.base, depth+1)
		s.paras, s.chars = slices.Concat(b.paras, s.paras), slices.Concat(b.chars, s.chars)
	}
	return s
}

func (d *doc) readLevel(at int) (level, int) {
	b := d.table
	l := level{start: cfb.I32(b, at), kind: cfb.U8(b, at+4), align: cfb.U8(b, at+5) & 3, follow: cfb.U8(b, at+15)}
	chars, paras := cfb.U8(b, at+24), cfb.U8(b, at+25)
	at += 28
	l.paras = cfb.Cut(b, at, paras)
	l.chars = cfb.Cut(b, at+paras, chars)
	at += paras + chars
	n := cfb.U16(b, at)
	if s := cfb.Cut(b, at+2, n*2); s != nil {
		l.text = cfb.UTF16(s)
	}
	return l, at + 2 + n*2
}

func (d *doc) readLists() {
	heads := d.part(73)
	at := cfb.U32(d.main, 154+73*8) + cfb.U32(d.main, 154+73*8+4) // the levels follow the table
	for i := range max(0, cfb.I16(heads, 0)) {
		head := cfb.Cut(heads, 2+i*28, 28)
		if head == nil {
			break
		}
		count := 9
		if head[26]&1 != 0 {
			count = 1
		}
		var levels []level
		for range count {
			var l level
			l, at = d.readLevel(at)
			levels = append(levels, l)
		}
		d.lists[cfb.U32(head, 0)] = levels
	}

	uses := d.part(74)
	at = cfb.U32(d.main, 154+74*8) + 4 + cfb.U32(uses, 0)*16
	for i := range min(cfb.U32(uses, 0), len(uses)/16) {
		use := listUse{id: cfb.U32(uses, 4+i*16), starts: map[int]int{}, levels: map[int]level{}}
		at += 4
		for range cfb.U8(uses, 4+i*16+12) {
			start, flags := cfb.I32(d.table, at), cfb.U32(d.table, at+4)
			at += 8
			if flags&0x20 != 0 {
				var l level
				l, at = d.readLevel(at)
				use.levels[flags&15] = l
			} else if flags&0x10 != 0 {
				use.starts[flags&15] = start
			}
		}
		d.uses = append(d.uses, use)
	}
}

// listNumber gives the number a list goes by in the .docx. Word counts on across
// all uses of one list, the PDF writer only within one number.
func (d *doc) listNumber(n int) int {
	if n < 1 || n > len(d.uses) || len(d.uses[n-1].starts)+len(d.uses[n-1].levels) > 0 {
		return n
	}
	for i, use := range d.uses {
		if use.id == d.uses[n-1].id && len(use.starts)+len(use.levels) == 0 {
			return i + 1
		}
	}
	return n
}

func (d *doc) listLevel(list, n int) *level {
	if list < 1 || list > len(d.uses) {
		return nil
	}
	use := d.uses[list-1]
	if l, ok := use.levels[n]; ok {
		return &l
	}
	if levels := d.lists[use.id]; n < len(levels) {
		return &levels[n]
	}
	return nil
}

type piece struct {
	from, to int // characters
	at       int // bytes
	wide     int
	changes  []byte
}

func (d *doc) readText() error {
	clx := d.part(33)
	var changes [][]byte
	for len(clx) > 3 && clx[0] == 1 {
		n := cfb.U16(clx, 1)
		changes = append(changes, cfb.Cut(clx, 3, n))
		clx = clx[min(3+n, len(clx)):]
	}
	if len(clx) < 5 || clx[0] != 2 {
		return cfb.ErrBroken
	}
	clx = clx[5:min(len(clx), 5+cfb.U32(clx, 1))]
	n := (len(clx) - 4) / 12
	total := 0
	for i := range 8 { // main text, notes, headers, comments, text boxes
		if i != 3 {
			total += cfb.U32(d.main, 76+i*4)
		}
	}
	if total > maxText || n <= 0 {
		return cfb.ErrBroken
	}
	d.text = make([]rune, 0, total+2)
	var pieces []piece
	for i := range n {
		p := piece{from: cfb.U32(clx, i*4), to: cfb.U32(clx, i*4+4)}
		pcd := clx[(n+1)*4+i*8:]
		p.at, p.wide = cfb.U32(pcd, 2), 2
		if p.at&(1<<30) != 0 {
			p.at, p.wide = (p.at&^(1<<30))/2, 1
		}
		if prm := cfb.U16(pcd, 6); prm&1 != 0 && prm>>1 < len(changes) {
			p.changes = changes[prm>>1]
		}
		if p.from != len(d.text) || p.to < p.from || p.to > total+2 {
			return cfb.ErrBroken
		}
		b := cfb.Cut(d.main, p.at, (p.to-p.from)*p.wide)
		if b == nil {
			return cfb.ErrBroken
		}
		for j := 0; j < len(b); j += p.wide {
			if p.wide == 2 {
				d.text = append(d.text, rune(le.Uint16(b[j:])))
			} else {
				d.text = append(d.text, charmap.Windows1252.DecodeByte(b[j]))
			}
		}
		pieces = append(pieces, p)
	}

	// Looks are stored by position in the file, so they are found per piece.
	chars, paras := d.spans(12, true), d.spans(13, false)
	overlap := func(list []span, p piece, do func(from int, s span)) {
		end := p.at + (p.to-p.from)*p.wide
		for i := sort.Search(len(list), func(i int) bool { return list[i].to > p.at }); i < len(list) && list[i].from < end; i++ {
			do(p.from+max(0, list[i].from-p.at)/p.wide, list[i])
		}
	}
	for _, p := range pieces {
		d.paras = append(d.paras, paraRun{from: p.from, look: d.newPara(0, nil, nil)})
		overlap(paras, p, func(from int, s span) {
			d.paras = append(d.paras, paraRun{from, d.newPara(cfb.U16(s.changes, 0), cfb.Cut(s.changes, 2, len(s.changes)-2), p.changes)})
		})
	}
	for _, p := range pieces {
		// The look of characters builds on the style of their paragraph.
		type key struct {
			style int
			from  int
		}
		looks := map[key]char{}
		add := func(from int, s span) {
			end := min(p.to, p.from+(s.to-p.at+p.wide-1)/p.wide)
			for at := from; at < end; {
				q := d.paraIndex(at)
				id := d.paras[q].look.style
				k := key{id, s.from}
				look, ok := looks[k]
				if !ok {
					base := d.styleChar(id)
					look = base.apply(d, slices.Concat(s.changes, p.changes), base)
					looks[k] = look
				}
				d.runs = append(d.runs, run{at, look})
				if q+1 >= len(d.paras) {
					break
				}
				at = d.paras[q+1].from
			}
		}
		overlap(chars, p, add)
	}
	if len(d.runs) == 0 {
		d.runs = []run{{0, d.styleChar(0)}}
	}
	return nil
}

func (d *doc) styleChar(n int) char {
	return char{size: 20, font: d.font, fontAsia: -1, fontElse: -1}.apply(d, d.style(n, 0).chars, char{})
}

func (d *doc) newPara(n int, own, piece []byte) para {
	p, ok := d.looks[n]
	if !ok {
		p = para{style: n}.apply(d, d.style(n, 0).paras)
		p.row = nil
		d.looks[n] = p
	}
	return p.apply(d, own).apply(d, piece)
}

type span struct {
	from, to int // bytes
	changes  []byte
}

// spans lists the looks of characters or paragraphs, from pages of 512 bytes.
func (d *doc) spans(part int, chars bool) []span {
	plc := d.part(part)
	n := (len(plc) - 4) / 8
	var out []span
	for i := range max(n, 0) {
		page := cfb.Cut(d.main, cfb.U32(plc, (n+1)*4+i*4)&0x3FFFFF*512, 512)
		if page == nil {
			continue
		}
		count := int(page[511])
		for j := range count {
			s := span{from: cfb.U32(page, j*4), to: cfb.U32(page, j*4+4)}
			if s.to <= s.from || len(out) > 0 && s.from < out[len(out)-1].to {
				continue
			}
			if chars {
				if at := cfb.U8(page, (count+1)*4+j) * 2; at > 0 {
					s.changes = cfb.Cut(page, at+1, cfb.U8(page, at))
				}
			} else if at := cfb.U8(page, (count+1)*4+j*13) * 2; at > 0 {
				if size := cfb.U8(page, at); size > 0 {
					s.changes = cfb.Cut(page, at+1, size*2-1)
				} else {
					s.changes = cfb.Cut(page, at+2, cfb.U8(page, at+1)*2)
				}
			}
			out = append(out, s)
		}
	}
	return out
}

func (d *doc) paraIndex(at int) int {
	return max(0, sort.Search(len(d.paras), func(i int) bool { return d.paras[i].from > at })-1)
}

func (d *doc) runIndex(at int) int {
	return max(0, sort.Search(len(d.runs), func(i int) bool { return d.runs[i].from > at })-1)
}
