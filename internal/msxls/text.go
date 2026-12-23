package msxls

import (
	"slices"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// codePages names the encodings a BIFF5 file may use, by the number of its
// CODEPAGE record. The ones missing are read as Windows-1252.
var codePages = map[int]string{
	866: "ibm866", 874: "windows-874", 932: "shift_jis", 936: "gbk",
	949: "euc-kr", 950: "big5", 10000: "macintosh", 1250: "windows-1250",
	1251: "windows-1251", 1252: "windows-1252", 1253: "windows-1253",
	1254: "windows-1254", 1255: "windows-1255", 1256: "windows-1256",
	1257: "windows-1257", 1258: "windows-1258", 65001: "utf-8",
}

// encoding gives the encoding of the byte strings of a file.
func encodingFor(code int) encoding.Encoding {
	name, ok := codePages[code]
	if !ok {
		name = "windows-1252"
	}
	e, err := htmlindex.Get(name)
	if err != nil {
		return nil
	}
	return e
}

// latin1 reads bytes as the code points they hold, which is how BIFF8 stores
// text that is not Unicode.
func latin1(data []byte) string {
	var b strings.Builder
	b.Grow(len(data))
	for _, c := range data {
		b.WriteRune(rune(c))
	}
	return b.String()
}

// decode reads a byte string of a file that is not Unicode.
func (b *book) decode(data []byte) string {
	if b.enc == nil || len(data) == 0 {
		return latin1(data)
	}
	out, err := b.enc.NewDecoder().Bytes(data)
	if err != nil {
		return latin1(data)
	}
	return string(out)
}

// text reads a string at data[at]: its length in length bytes (1 for the
// records of BIFF2 to 5 that carry a byte length), then the flag that tells
// Unicode from the code page, then the characters. It gives the offset after it.
func (b *book) text(data []byte, at, length int) (string, int) {
	n := cfb.U16(data, at)
	if length == 1 {
		n = cfb.U8(data, at)
	}
	at += length
	if b.biff >= 80 {
		flags := cfb.U8(data, at)
		at++
		if flags&1 != 0 {
			s := cfb.Cut(data, at, n*2)
			return cfb.UTF16(s), at + len(s)
		}
		s := cfb.Cut(data, at, n) // Unicode too, without the empty halves
		return latin1(s), at + len(s)
	}
	s := cfb.Cut(data, at, n)
	return b.decode(s), at + len(s)
}

// long reads a text record whose rest stands in the CONTINUE records after it.
func (b *book) long(rs []record) string {
	parts := [][]byte{rs[0].body}
	for _, r := range rs[1:] {
		if r.kind != recContinue {
			break
		}
		parts = append(parts, r.body)
	}
	if b.biff < 80 {
		text, _ := b.text(slices.Concat(parts...), 0, 2)
		return text
	}
	f := &frag{parts: parts, b: b}
	head := f.read(3)
	if len(head) < 3 {
		return ""
	}
	return f.chars(cfb.U16(head, 0), 1+int(head[2]&1))
}

// frag reads a shared string table that may be split anywhere over the record
// that holds it and the CONTINUE records after it: a string, or even one
// character, may end at a split, and the flag that tells the width of the
// characters starts again at the beginning of every CONTINUE.
type frag struct {
	parts [][]byte
	part  int
	at    int
	b     *book
}

func (f *frag) read(n int) []byte {
	out := make([]byte, 0, max(n, 0))
	for n > 0 {
		if f.part >= len(f.parts) {
			return nil
		}
		cur := f.parts[f.part]
		if f.at >= len(cur) {
			f.part++
			f.at = 0
			continue
		}
		take := min(n, len(cur)-f.at)
		out = append(out, cur[f.at:f.at+take]...)
		f.at += take
		n -= take
	}
	f.b.spend(len(out)/16 + 1)
	return out
}

func (f *frag) chars(n, wide int) string {
	var b strings.Builder
	for n > 0 {
		if f.part >= len(f.parts) {
			return b.String()
		}
		cur := f.parts[f.part]
		if have := (len(cur) - f.at) / wide; have > 0 {
			take := min(n, have)
			s := cur[f.at : f.at+take*wide]
			if wide == 2 {
				b.WriteString(cfb.UTF16(s))
			} else {
				b.WriteString(latin1(s))
			}
			f.at += take * wide
			n -= take
		}
		if n == 0 {
			break
		}
		f.part++
		f.at = 0
		if f.part >= len(f.parts) || len(f.parts[f.part]) == 0 {
			return b.String()
		}
		wide = 1
		if f.parts[f.part][0]&1 != 0 {
			wide = 2
		}
		f.at = 1
	}
	f.b.spend(b.Len() / 16)
	return b.String()
}

// run is a stretch of a string in one font, from a character of it.
type run struct{ at, font int }

// item is one shared string with the looks inside it, if any.
type item struct {
	text string
	runs []run
}

// readSST reads the shared strings, which the cells name by number.
func (b *book) readSST(all []record) {
	for i, r := range all {
		if r.kind != recSST {
			continue
		}
		parts := [][]byte{r.body}
		for j := i + 1; j < len(all) && all[j].kind == recContinue; j++ {
			parts = append(parts, all[j].body)
		}
		f := &frag{parts: parts, b: b}
		f.read(4) // the count of references, which we do not need
		head := f.read(4)
		if len(head) < 4 {
			return
		}
		count := min(cfb.U32(head, 0), len(b.stream)/4)
		b.sst = make([]item, 0, min(count, 1<<16))
		for range count {
			head := f.read(2)
			if len(head) < 2 {
				return
			}
			chars := cfb.U16(head, 0)
			flags := f.read(1)
			if len(flags) < 1 {
				return
			}
			rich, ext := 0, 0
			if flags[0]&0x08 != 0 {
				if v := f.read(2); len(v) == 2 {
					rich = cfb.U16(v, 0)
				}
			}
			if flags[0]&0x04 != 0 {
				if v := f.read(4); len(v) == 4 {
					ext = cfb.U32(v, 0)
				}
			}
			wide := 1
			if flags[0]&1 != 0 {
				wide = 2
			}
			b.spend(64)
			it := item{text: f.chars(chars, wide)}
			for range min(rich, len(b.stream)) {
				v := f.read(4)
				if len(v) < 4 {
					break
				}
				it.runs = append(it.runs, run{cfb.U16(v, 0), cfb.U16(v, 2)})
			}
			if ext > 0 {
				f.read(min(ext, len(b.stream)))
			}
			b.sst = append(b.sst, it)
		}
		return
	}
}

// runs reads the looks of a string that carries them inside its record: four
// bytes for each in BIFF8, two before it.
func (b *book) runs(data []byte, at int) []run {
	n, size := cfb.U16(data, at), 4
	if b.biff < 80 {
		n, size = cfb.U8(data, at), 2
		at++
	} else {
		at += 2
	}
	var out []run
	for range min(n, (len(data)-at)/size) {
		if size == 4 {
			out = append(out, run{cfb.U16(data, at), cfb.U16(data, at+2)})
		} else {
			out = append(out, run{cfb.U8(data, at), cfb.U8(data, at+1)})
		}
		at += size
	}
	return out
}
