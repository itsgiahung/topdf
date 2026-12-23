package msxls

import (
	"math"
	"strings"
	"unicode"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// area is a reference a formula names: a sheet and a range of cells in it.
type area struct {
	set                    bool
	sheet                  int // -1 when the sheet is not one of this workbook
	row1, row2, col1, col2 int
}

// readArea reads the first reference of a stream of formula tokens, which is
// all a chart series needs.
func (b *book) readArea(tokens []byte) (area, bool) {
	if all := b.readAreas(tokens); len(all) > 0 {
		return all[0], true
	}
	return area{}, false
}

// readAreas reads the references of a name: one, or several joined by a union,
// as a print area of several ranges or titles of rows and columns are.
func (b *book) readAreas(tokens []byte) (out []area) {
	for len(tokens) > 0 && len(out) < 64 {
		size, a := 0, area{}
		kind := tokens[0]
		if kind >= 0x40 { // the classes of a token: 0x3B, 0x5B and 0x7B are one
			kind = kind&0x1F | 0x20
		}
		switch kind {
		case 0x10, 0x15: // union, parentheses
			size = 1
		case 0x29: // PtgMemFunc: the references follow
			size = 3
		case 0x26: // PtgMemArea: so they do here
			size = 7
		case 0x3B: // PtgArea3d
			if size = 11; len(tokens) >= size {
				a = b.bounds(cfb.U16(tokens, 1), tokens[3:11])
			}
		case 0x3A: // PtgRef3d
			if size = 7; len(tokens) >= size {
				row, col := cfb.U16(tokens, 3), cfb.U16(tokens, 5)&0x3FFF
				a = area{true, b.sheetOf(cfb.U16(tokens, 1)), row, row, col, col}
			}
		case 0x25, 0x2D: // PtgArea
			if size = 9; len(tokens) >= size {
				a = b.bounds(-1, tokens[1:9])
			}
		case 0x24, 0x2C: // PtgRef
			if size = 5; len(tokens) >= size {
				row, col := cfb.U16(tokens, 1), cfb.U16(tokens, 3)&0x3FFF
				a = area{true, -1, row, row, col, col}
			}
		}
		if size == 0 || len(tokens) < size {
			break
		}
		if a.set {
			out = append(out, a)
		}
		tokens = tokens[size:]
	}
	return out
}

func (b *book) bounds(sheet int, d []byte) area {
	return area{
		set:   true,
		sheet: b.sheetOf(sheet),
		row1:  cfb.U16(d, 0), row2: cfb.U16(d, 2),
		col1: cfb.U16(d, 4) & 0x3FFF, col2: cfb.U16(d, 6) & 0x3FFF,
	}
}

// sheetOf turns the number of an external sheet reference into a sheet of this
// workbook, -1 when it names another one.
func (b *book) sheetOf(extern int) int {
	if extern < 0 || extern >= len(b.externs) {
		return -1
	}
	ref := b.externs[extern]
	if !b.inside[ref[0]] || ref[1] < 0 || ref[1] >= len(b.sheets) {
		return -1
	}
	return ref[1]
}

// text gives the reference as a reader writes it, with the sheet.
func (a area) text(b *book) string {
	if !a.set || a.sheet < 0 || a.sheet >= len(b.sheets) {
		return ""
	}
	prefix := quote(b.sheets[a.sheet].name) + "!"
	if a.row1 > a.row2 || a.col1 > a.col2 || a.col1 > 16383 || a.row1 > 65535 {
		return ""
	}
	start := "$" + letters(a.col1+1) + "$" + itoa(a.row1+1)
	end := "$" + letters(a.col2+1) + "$" + itoa(a.row2+1)
	if start == end {
		return prefix + start
	}
	return prefix + start + ":" + end
}

// titles gives a print title as a reader wants it: whole rows or whole columns.
func (a area) titles(b *book) string {
	if !a.set || a.sheet < 0 || a.sheet >= len(b.sheets) {
		return ""
	}
	prefix := quote(b.sheets[a.sheet].name) + "!"
	switch {
	case a.col1 == 0 && a.col2 >= 255:
		return prefix + "$" + itoa(a.row1+1) + ":$" + itoa(a.row2+1)
	case a.row1 == 0 && a.row2 >= 65535:
		return prefix + "$" + letters(a.col1+1) + ":$" + letters(a.col2+1)
	}
	return ""
}

// quote puts the quotes around a sheet name that needs them.
func quote(name string) string {
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' {
			return "'" + strings.ReplaceAll(name, "'", "''") + "'"
		}
	}
	return name
}

// functions are those a conditional format is likely to use, by their number in
// [MS-XLS] 2.5.198.17. args is -1 when the token says how many there are.
var functions = map[int]struct {
	name string
	args int
}{
	0: {"COUNT", -1}, 1: {"IF", -1}, 2: {"ISNA", 1}, 3: {"ISERROR", 1}, 4: {"SUM", -1},
	5: {"AVERAGE", -1}, 6: {"MIN", -1}, 7: {"MAX", -1}, 8: {"ROW", -1}, 9: {"COLUMN", -1},
	10: {"NA", 0}, 24: {"ABS", 1}, 25: {"INT", 1}, 27: {"ROUND", 2}, 29: {"INDEX", -1},
	31: {"MID", 3}, 32: {"LEN", 1}, 33: {"VALUE", 1}, 34: {"TRUE", 0}, 35: {"FALSE", 0},
	36: {"AND", -1}, 37: {"OR", -1}, 38: {"NOT", 1}, 39: {"MOD", 2}, 64: {"MATCH", -1},
	65: {"DATE", 3}, 67: {"DAY", 1}, 68: {"MONTH", 1}, 69: {"YEAR", 1}, 70: {"WEEKDAY", -1},
	74: {"NOW", 0}, 76: {"ROWS", 1}, 77: {"COLUMNS", 1}, 82: {"SEARCH", -1}, 100: {"CHOOSE", -1},
	101: {"HLOOKUP", -1}, 102: {"VLOOKUP", -1}, 111: {"CHAR", 1}, 112: {"LOWER", 1},
	113: {"UPPER", 1}, 115: {"LEFT", -1}, 116: {"RIGHT", -1}, 117: {"EXACT", 2}, 118: {"TRIM", 1},
	124: {"FIND", -1}, 126: {"ISERR", 1}, 127: {"ISTEXT", 1}, 128: {"ISNUMBER", 1},
	129: {"ISBLANK", 1}, 169: {"COUNTA", -1}, 183: {"PRODUCT", -1}, 212: {"ROUNDUP", 2},
	213: {"ROUNDDOWN", 2}, 216: {"RANK", -1}, 221: {"TODAY", 0}, 227: {"MEDIAN", -1},
	228: {"SUMPRODUCT", -1}, 325: {"LARGE", 2}, 326: {"SMALL", 2}, 345: {"SUMIF", -1},
	346: {"COUNTIF", 2}, 347: {"COUNTBLANK", 1},
}

// operators are the signs of the tokens 0x03 to 0x11.
var operators = [...]string{"+", "-", "*", "/", "^", "&", "<", "<=", "=", ">=", ">", "<>", " ", ",", ":"}

// formula writes the tokens of a conditional format as a reader types them in
// the cell (row, col), from which its relative references count. It fails on a
// token it does not know.
func (b *book) formula(t []byte, row, col int) (string, bool) {
	var stack []string
	// join takes the last n values off the stack and puts one made of them.
	join := func(n int, before, sep, after string) bool {
		if n < 0 || n > len(stack) {
			return false
		}
		size := len(before) + len(after) + len(sep)*n
		for _, s := range stack[len(stack)-n:] {
			size += len(s)
		}
		if size > 8192 { // the longest formula Excel allows
			return false
		}
		b.spend(size)
		s := before + strings.Join(stack[len(stack)-n:], sep) + after
		stack = append(stack[:len(stack)-n], s)
		return true
	}
	// corner reads one end of a reference. In the "N" tokens a relative part is
	// a distance from the cell, and it wraps around the sheet.
	corner := func(r, c int, offset bool) string {
		flags := c
		c &= 0x3FFF
		if offset && flags&0x8000 != 0 {
			r = (row + r) & 0xFFFF
		}
		if offset && flags&0x4000 != 0 {
			c = (col + c) & 0xFF
		}
		out := letters(c+1) + "$"
		if flags&0x8000 != 0 {
			out = out[:len(out)-1]
		}
		out += itoa(r + 1)
		if flags&0x4000 == 0 {
			out = "$" + out
		}
		return out
	}
	for len(t) > 0 {
		kind := t[0]
		if kind >= 0x40 {
			kind = kind&0x1F | 0x20
		}
		size, ok := 1, true
		switch {
		case kind >= 0x03 && kind <= 0x11:
			ok = join(2, "", operators[kind-0x03], "")
		case kind == 0x12:
			ok = join(1, "+", "", "")
		case kind == 0x13:
			ok = join(1, "-", "", "")
		case kind == 0x14:
			ok = join(1, "", "", "%")
		case kind == 0x15:
			ok = join(1, "(", "", ")")
		case kind == 0x16: // an argument left out
			stack = append(stack, "")
		case kind == 0x17: // text
			n, wide := cfb.U8(t, 1), 1+cfb.U8(t, 2)&1
			size = 3 + n*wide
			raw := cfb.Cut(t, 3, n*wide)
			if len(raw) != n*wide {
				return "", false
			}
			s := ""
			if wide == 2 {
				s = cfb.UTF16(raw)
			} else {
				s = b.decode(raw)
			}
			b.spend(len(s) + 1)
			stack = append(stack, `"`+strings.ReplaceAll(s, `"`, `""`)+`"`)
		case kind == 0x19: // attributes: only SUM of one range changes the text
			flags := cfb.U8(t, 1)
			size = 4
			if flags&0x04 != 0 { // the jump table of CHOOSE
				size += (cfb.U16(t, 2) + 1) * 2
			}
			if flags&0x10 != 0 {
				ok = join(1, "SUM(", "", ")")
			}
		case kind == 0x1C:
			size = 2
			stack = append(stack, errorName(cfb.U8(t, 1)))
		case kind == 0x1D:
			size = 2
			stack = append(stack, [2]string{"FALSE", "TRUE"}[min(cfb.U8(t, 1), 1)])
		case kind == 0x1E:
			size = 3
			stack = append(stack, itoa(cfb.U16(t, 1)))
		case kind == 0x1F:
			size = 9
			v := f64(t, 1)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return "", false
			}
			stack = append(stack, value(v))
		case kind == 0x21 || kind == 0x22:
			size = 3
			id, n := cfb.U16(t, 1), -1
			if kind == 0x22 {
				size, n, id = 4, cfb.U8(t, 1), cfb.U16(t, 2)
			}
			f, known := functions[id]
			if kind == 0x21 {
				n = f.args
			}
			ok = known && join(n, f.name+"(", ",", ")")
		case kind == 0x24 || kind == 0x2C:
			size = 5
			stack = append(stack, corner(cfb.U16(t, 1), cfb.U16(t, 3), kind == 0x2C))
		case kind == 0x25 || kind == 0x2D:
			size = 9
			stack = append(stack, corner(cfb.U16(t, 1), cfb.U16(t, 5), kind == 0x2D)+
				":"+corner(cfb.U16(t, 3), cfb.U16(t, 7), kind == 0x2D))
		default:
			return "", false
		}
		if !ok || size > len(t) || len(stack) > 256 {
			return "", false
		}
		b.spend(8)
		t = t[size:]
	}
	if len(stack) != 1 {
		return "", false
	}
	return stack[0], true
}
