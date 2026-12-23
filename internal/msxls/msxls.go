package msxls

import (
	"errors"
	"fmt"

	"golang.org/x/text/encoding"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// ErrPassword is returned for a file that needs a password.
var ErrPassword = errors.New("msxls: the file has a password")

// maxText bounds the text we keep, and maxOutput the size of the .xlsx: a
// crafted file can name the same bytes many times.
const (
	maxText   = 8 << 20
	maxOutput = 256 << 20
)

// ToXlsx converts a .xls file.
func ToXlsx(file []byte) (xlsx []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			xlsx, err = nil, fmt.Errorf("%w: %v", cfb.ErrBroken, r)
		}
	}()
	b := &book{stream: workbook(file)}
	if err := b.read(); err != nil {
		return nil, err
	}
	return b.write()
}

// workbook gives the BIFF stream of a file: the workbook one inside the
// container, or the file itself when an old writer left the container out.
func workbook(file []byte) []byte {
	const signature = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"
	if len(file) >= 8 && string(file[:8]) == signature {
		parts, err := cfb.Streams(file)
		if err != nil {
			panic(cfb.ErrBroken)
		}
		if s := parts["workbook"]; len(s) > 0 {
			return s
		}
		if s := parts["book"]; len(s) > 0 {
			return s
		}
		panic(cfb.ErrBroken)
	}
	return file
}

// book is a workbook being read.
type book struct {
	stream  []byte
	biff    int // 50 or 80
	enc     encoding.Encoding
	fonts   []font
	xfs     []xf
	formats map[int]string
	palette map[int]uint32
	sst     []item
	names   []name
	externs [][3]int
	inside  map[int]bool // the SUPBOOK records that name this workbook
	date04  bool
	group   []byte // the drawing records of the workbook, where its pictures are
	pics    []picture
	sheets  []*sheet
	work    int
	out     writer
	dxfs    []string       // what conditional formats change
	dxfAt   map[string]int // each one once
}

// bound is one BOUNDSHEET record: where its substream starts and what it is.
type bound struct {
	at   int
	kind int // 0 worksheet, 1 macro, 2 chart, 6 module
	vis  int
	name string
}

// name is a defined name of the workbook, with its formula as tokens.
type name struct {
	text    string
	scope   int
	builtin bool
	tokens  []byte
}

// spend bounds the work on a crafted file.
func (b *book) spend(n int) {
	if b.work += n; b.work > maxWork {
		panic("too much work")
	}
}

func (b *book) read() error {
	all := records(b.stream)
	if len(all) == 0 || !isBOF(all[0]) {
		return cfb.ErrBroken
	}
	if b.biff = version(cfb.U16(all[0].body, 0)); b.biff < 50 {
		return cfb.ErrBroken
	}
	end := len(all)
	for i, r := range all {
		if r.kind == recEOF {
			end = i + 1
			break
		}
	}
	head := all[:end]
	for _, r := range head {
		if r.kind == recFilePass {
			return ErrPassword
		}
	}

	b.formats = map[int]string{}
	for k, v := range builtinFormats {
		b.formats[k] = v
	}
	b.palette = map[int]uint32{}
	for i, c := range defaultPalette {
		b.palette[i+8] = c
	}
	for i, c := range firstColours {
		b.palette[i] = c
	}
	b.inside = map[int]bool{}

	code := 1252
	for _, r := range head {
		if r.kind == recCodePage {
			code = cfb.U16(r.body, 0)
			break
		}
	}
	b.enc = encodingFor(code)
	for _, r := range head {
		if r.kind == recDate1904 && cfb.U16(r.body, 0) != 0 {
			b.date04 = true
		}
	}

	var bounds []bound
	sup := 0
	for _, r := range head {
		switch r.kind {
		case recFont:
			b.readFont(r.body)
		case recFormat, recFormatOld:
			b.readFormat(r.body)
		case recXF:
			b.readXF(r.body)
		case recPalette:
			b.readPalette(r.body)
		case recBoundSheet:
			bounds = append(bounds, b.readBound(r.body))
		case recSupBook:
			if cfb.U16(r.body, 2) == 0x0401 {
				b.inside[sup] = true
			}
			sup++
		case recExternSheet:
			for i := range min(cfb.U16(r.body, 0), (len(r.body)-2)/6) {
				at := 2 + i*6
				b.externs = append(b.externs, [3]int{cfb.U16(r.body, at), cfb.U16(r.body, at+2), cfb.U16(r.body, at+4)})
			}
		case recName:
			b.readName(r.body)
		}
	}
	b.readSST(head)
	// Large pictures run on in more records of the same kind.
	for i, r := range head {
		if r.kind != recDrawingGroup {
			continue
		}
		b.group = append(b.group, r.body...)
		for j := i + 1; j < len(head) && head[j].kind == recContinue; j++ {
			b.group = append(b.group, head[j].body...)
		}
	}
	b.readPictures()

	bounds = bounds[:min(len(bounds), 1000)] // far more than anybody prints
	seen := map[int]bool{}                   // sheets that share one place would cost its size each time
	for i, bd := range bounds {
		if bd.kind != 0 && bd.kind != 2 || seen[bd.at] {
			continue // macros and modules do not print
		}
		seen[bd.at] = true
		to := len(b.stream)
		for _, other := range bounds[i+1:] {
			if other.at > bd.at && other.at < to {
				to = other.at
			}
		}
		s := &sheet{book: b, name: bd.name, state: bd.vis, kind: bd.kind, index: i}
		if bd.at >= 0 && bd.at < to {
			s.all = sub(all, bd.at, to)
		}
		b.sheets = append(b.sheets, s)
	}
	if len(b.sheets) == 0 {
		return cfb.ErrBroken
	}
	for _, s := range b.sheets {
		s.read(b)
	}
	return nil
}

func (b *book) readBound(d []byte) bound {
	bd := bound{at: cfb.U32(d, 0), vis: cfb.U8(d, 4), kind: cfb.U8(d, 5)}
	bd.name, _ = b.text(d, 6, 1)
	return bd
}

func (b *book) readFont(d []byte) {
	if len(b.fonts) == 4 { // the number 4 is never used
		b.fonts = append(b.fonts, font{name: "Dummy Font", height: 200, weight: 400})
	}
	if len(d) < 15 {
		return
	}
	f := font{
		height:    cfb.U16(d, 0),
		options:   cfb.U16(d, 2),
		colour:    cfb.U16(d, 4),
		weight:    cfb.U16(d, 6),
		escape:    cfb.U16(d, 8),
		underline: cfb.U8(d, 10),
		family:    cfb.U8(d, 11),
		charset:   cfb.U8(d, 12),
	}
	f.name, _ = b.text(d, 14, 1)
	b.fonts = append(b.fonts, f)
}

func (b *book) readFormat(d []byte) {
	if len(d) < 3 {
		return
	}
	code, _ := b.text(d, 2, 2)
	b.formats[cfb.U16(d, 0)] = code
}

func (b *book) readPalette(d []byte) {
	for i := range min(cfb.U16(d, 0), (len(d)-2)/4) {
		at := 2 + i*4
		// A LongRGB is red, green, blue and a spare byte.
		b.palette[i+8] = uint32(cfb.U8(d, at))<<16 | uint32(cfb.U8(d, at+1))<<8 | uint32(cfb.U8(d, at+2))
	}
}

func (b *book) readName(d []byte) {
	if len(d) < 15 {
		return
	}
	flags, tokens := cfb.U16(d, 0), cfb.U16(d, 4)
	// The length of the name stands apart from it, at the start of the record.
	text, at := b.text(append([]byte{d[3]}, d[14:]...), 0, 1)
	at += 13
	n := name{text: text, builtin: flags&0x20 != 0, tokens: cfb.Cut(d, at, tokens)}
	if scope := cfb.U16(d, 8); scope > 0 {
		n.scope = scope - 1
	} else {
		n.scope = -1
	}
	if n.builtin && len(n.text) > 0 {
		if built, ok := builtinNames[int(n.text[0])]; ok {
			n.text = built
		}
	}
	b.names = append(b.names, n)
}

// colour gives the RGB of a colour of the palette, "" when the file says that
// the cell takes the one of its context.
func (b *book) colour(index int) string {
	if index == 0x7FFF || index >= 64 {
		return ""
	}
	rgb, ok := b.palette[index]
	if !ok {
		return ""
	}
	return fmt.Sprintf("FF%02X%02X%02X", rgb>>16&0xFF, rgb>>8&0xFF, rgb&0xFF)
}
