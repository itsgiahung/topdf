package rtfdocx

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// charsetCP is the code page of a font charset, which wins over \ansicpg for
// text in that font.
var charsetCP = map[int]int{
	77: 10000, 128: 932, 129: 949, 130: 949, 134: 936, 136: 950,
	161: 1253, 162: 1254, 163: 1258, 177: 1255, 178: 1256, 186: 1257,
	204: 1251, 222: 874, 238: 1250, 255: 437,
}

var singleByte = map[int]*charmap.Charmap{
	437: charmap.CodePage437, 850: charmap.CodePage850, 852: charmap.CodePage852,
	855: charmap.CodePage855, 858: charmap.CodePage858, 860: charmap.CodePage860,
	862: charmap.CodePage862, 863: charmap.CodePage863, 865: charmap.CodePage865,
	866: charmap.CodePage866, 874: charmap.Windows874, 10000: charmap.Macintosh,
	1250: charmap.Windows1250, 1251: charmap.Windows1251, 1252: charmap.Windows1252,
	1253: charmap.Windows1253, 1254: charmap.Windows1254, 1255: charmap.Windows1255,
	1256: charmap.Windows1256, 1257: charmap.Windows1257, 1258: charmap.Windows1258,
}

var multiByte = map[int]encoding.Encoding{
	932: japanese.ShiftJIS, 936: simplifiedchinese.GBK, 949: korean.EUCKR, 950: traditionalchinese.Big5,
}

// codepage is the one the text at the cursor is written in.
func (c *conv) codepage() int {
	if f := c.fontAt(c.st.chp.font); f != nil && f.charset != 0 && f.charset != 1 {
		if cp := charsetCP[f.charset]; cp != 0 {
			return cp
		}
	}
	if c.ansicpg != 0 {
		return c.ansicpg
	}
	return 1252
}

// decode turns the bytes of the file into letters.
func (c *conv) decode(b []byte) string {
	if f := c.fontAt(c.st.chp.font); f != nil && f.symbol() {
		return symbolText(b)
	}
	ascii := true
	for _, x := range b {
		if x >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	cp := c.codepage()
	if cp == 65001 {
		return string(b)
	}
	if cm := singleByte[cp]; cm != nil {
		if b, ok := charmapBytes(cm, b); ok {
			return b
		}
	}
	if e := multiByte[cp]; e != nil {
		out, err := e.NewDecoder().Bytes(b)
		if err == nil {
			return string(out)
		}
	}
	return latin1(b)
}

func charmapBytes(cm *charmap.Charmap, b []byte) (string, bool) {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, x := range b {
		r := cm.DecodeByte(x)
		if r == utf8.RuneError {
			sb.WriteRune(rune(x))
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String(), true
}

func latin1(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, x := range b {
		sb.WriteRune(rune(x))
	}
	return sb.String()
}

// symbolText puts the letters of a symbol font where Word has them, in the
// private use area; the renderer knows the usual fonts there.
func symbolText(b []byte) string {
	var sb strings.Builder
	sb.Grow(3 * len(b))
	for _, x := range b {
		if x > ' ' {
			sb.WriteRune(0xF000 + rune(x))
		} else {
			sb.WriteByte(x)
		}
	}
	return sb.String()
}
