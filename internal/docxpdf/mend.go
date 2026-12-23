package docxpdf

import (
	"encoding/binary"
	"slices"

	"golang.org/x/image/font/sfnt"
)

// mend repairs Carlito, whose upright faces draw Ậ, Ộ and Ệ without their hat,
// as Ạ, Ọ and Ẹ: it makes them of Â, Ô and Ê and the dot. It gives
// back a copy.
func mend(font []byte) []byte {
	font = slices.Clone(font)
	all, err := sfnt.Parse(font)
	if err != nil {
		return font
	}
	tables := map[string][]byte{}
	for i := range int(be(font, 4)) {
		at := 12 + 16*i
		if at+16 > len(font) {
			return font
		}
		from, size := int(be32(font, at+8)), int(be32(font, at+12))
		if from < 0 || size < 0 || from > len(font)-size {
			return font
		}
		tables[string(font[at:at+4])] = font[from : from+size : from+size]
	}
	glyf, loca := tables["glyf"], tables["loca"]
	long := be(tables["head"], 50) == 1
	var b sfnt.Buffer
	// place gives where in the glyf table a letter stands.
	place := func(r rune) (int, int, bool) {
		n, err := all.GlyphIndex(&b, r)
		i := int(n)
		if err != nil || i == 0 || len(loca) < 4*i+8 && (long || len(loca) < 2*i+4) {
			return 0, 0, false
		}
		from, to := 2*int(be(loca, 2*i)), 2*int(be(loca, 2*i+2))
		if long {
			from, to = int(be32(loca, 4*i)), int(be32(loca, 4*i+4))
		}
		return from, to, from >= 0 && from+10 < to && to <= len(glyf)
	}
	for _, pair := range [][2]rune{{'Ậ', 'Â'}, {'Ộ', 'Ô'}, {'Ệ', 'Ê'}} {
		from, to, ok := place(pair[0])
		hatFrom, hatTo, hatOK := place(pair[1])
		if !ok || !hatOK {
			continue
		}
		whole, hat := parts(glyf[from:to]), parts(glyf[hatFrom:hatTo])
		if len(whole) != 3 || len(hat) != 3 || be(whole[0], 2) != be(hat[0], 2) || be(whole[1], 2) != be(hat[1], 2) {
			continue // drawn in one piece, or with all its parts
		}
		// The hatted letter takes the place of the bare one, in the same bytes.
		n, _ := all.GlyphIndex(&b, pair[1])
		binary.BigEndian.PutUint16(whole[1][2:], uint16(n))
		copy(glyf[from+8:from+10], glyf[hatFrom+8:]) // and as high as it
	}
	return font
}

const more = 0x20 // another part follows

// parts cuts a glyph that is made of others into those; nil for any other.
func parts(glyph []byte) (out [][]byte) {
	if be(glyph, 0) != 0xFFFF {
		return nil
	}
	for at := 10; ; {
		flags, size := be(glyph, at), 6
		if flags&1 != 0 {
			size = 8
		}
		switch {
		case flags&8 != 0:
			size += 2
		case flags&0x40 != 0:
			size += 4
		case flags&0x80 != 0:
			size += 8
		}
		if at+size > len(glyph) {
			return nil
		}
		out = append(out, glyph[at:at+size])
		if at += size; flags&more == 0 {
			return out
		}
	}
}

// be and be32 give 0 past the end.
func be(b []byte, at int) uint16 {
	if at < 0 || at+2 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint16(b[at:])
}

func be32(b []byte, at int) uint32 { return uint32(be(b, at))<<16 | uint32(be(b, at+2)) }
