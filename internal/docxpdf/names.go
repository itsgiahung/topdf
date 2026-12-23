package docxpdf

import (
	"encoding/binary"
	"io"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

// faces reads the names of the fonts in a file, and nothing else of them: to
// parse each installed font whole took 100 MB and a third of a short letter's
// time.
func faces(r io.ReaderAt) (out []face) {
	read := func(at int64, n int) []byte {
		b := make([]byte, n)
		if got, _ := r.ReadAt(b, at); got != n {
			return nil
		}
		return b
	}
	be16, be32 := binary.BigEndian.Uint16, binary.BigEndian.Uint32
	offsets := []uint32{0}
	if head := read(0, 12); head != nil && string(head[:4]) == "ttcf" {
		offsets = nil
		n := int(min(be32(head[8:]), 1024))
		list := read(12, 4*n)
		for i := range len(list) / 4 {
			offsets = append(offsets, be32(list[4*i:]))
		}
	}
	for _, start := range offsets {
		head := read(int64(start), 12)
		if head == nil {
			continue
		}
		tables := read(int64(start)+12, 16*int(be16(head[4:])))
		// Variable fonts with CFF2 outlines cannot be drawn: to load one, of
		// 20 MB for Chinese, only costs memory.
		if hasTable(tables, "CFF2") {
			continue
		}
		for i := 0; i+16 <= len(tables); i += 16 {
			size := be32(tables[i+12:])
			if string(tables[i:i+4]) != "name" || size < 6 || size > 1<<20 {
				continue
			}
			if table := read(int64(be32(tables[i+8:])), int(size)); table != nil {
				out = append(out, faceFrom(table))
			}
		}
	}
	return out
}

func hasTable(directory []byte, tag string) bool {
	for i := 0; i+16 <= len(directory); i += 16 {
		if string(directory[i:i+4]) == tag {
			return true
		}
	}
	return false
}

// faceFrom makes the face of a "name" table. The style comes in the first of
// many languages, Catalan for those of Windows, so the PostScript name helps.
func faceFrom(table []byte) face {
	be16 := binary.BigEndian.Uint16
	name := func(id uint16) string {
		strs := int(be16(table[4:]))
		for i := range int(be16(table[2:])) {
			at := 6 + 12*i
			if at+12 > len(table) {
				break
			}
			e := table[at:]
			platform, encoding := be16(e), be16(e[2:])
			mac, windows := platform == 1 && encoding == 0, platform == 3 && encoding == 1
			if be16(e[6:]) != id || !mac && !windows {
				continue
			}
			from, n := strs+int(be16(e[10:])), int(be16(e[8:]))
			if from+n > len(table) {
				return ""
			}
			raw := table[from : from+n]
			if mac {
				s, _ := charmap.Macintosh.NewDecoder().Bytes(raw)
				return strings.ToLower(string(s))
			}
			wide := make([]uint16, len(raw)/2)
			for j := range wide {
				wide[j] = be16(raw[2*j:])
			}
			return strings.ToLower(string(utf16.Decode(wide)))
		}
		return ""
	}
	style, script := name(2), name(6)
	slanted := func(s string) bool { return strings.Contains(s, "italic") || strings.Contains(s, "oblique") }
	return face{name(1), strings.Contains(style, "bold") || strings.Contains(script, "-bold"), slanted(style) || slanted(script)}
}
