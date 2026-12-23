// Package odraw reads the drawing records ([MS-ODRAW]) that old Word, Excel and
// PowerPoint files share, and takes the pictures out of them.
package odraw

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	_ "image/jpeg" // the kinds Office stores
	_ "image/png"
	"io"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// Record is one item of an Office drawing ([MS-ODRAW]).
type Record struct {
	Kind, Instance int
	Body           []byte
	Container      bool
}

// First reads the record at the start of data, which may be cut short.
func First(data []byte) Record {
	body := cfb.Cut(data, 8, cfb.U32(data, 4))
	if body == nil {
		body = data[min(8, len(data)):]
	}
	head := cfb.U16(data, 0)
	return Record{cfb.U16(data, 2), head >> 4, body, head&15 == 15}
}

// Records splits data into its records; the last may be cut short.
func Records(data []byte) (out []Record) {
	for len(data) >= 8 {
		r := First(data)
		out = append(out, r)
		data = data[8+len(r.Body):]
	}
	return out
}

// Walk visits every record inside data.
func Walk(data []byte, depth int, visit func(Record)) {
	for _, r := range Records(data) {
		visit(r)
		if r.Container && depth < 12 {
			Walk(r.Body, depth+1, visit)
		}
	}
}

// Blip gives the picture in a Record and its file type, "" when it is not one
// that can be printed.
func Blip(r Record) ([]byte, string) {
	var kind string
	skip := 17
	switch r.Kind {
	case 0xF01A:
		return metafile(r, r.Instance == 0x3D5), "emf"
	case 0xF01B:
		return metafile(r, r.Instance == 0x217), "wmf"
	case 0xF01D, 0xF02A:
		kind = "jpeg"
		if r.Instance == 0x46B || r.Instance == 0x6E3 {
			skip += 16
		}
	case 0xF01E:
		kind = "png"
		if r.Instance == 0x6E1 {
			skip += 16
		}
	case 0xF01F:
		kind = "bmp"
		if r.Instance == 0x7A9 {
			skip += 16
		}
	case 0xF029:
		kind = "tiff"
		if r.Instance == 0x6E5 {
			skip += 16
		}
	default:
		return nil, ""
	}
	if len(r.Body) <= skip {
		return nil, ""
	}
	body := r.Body[skip:]
	if kind == "bmp" { // stored without the header of a file
		header := cfb.U32(body, 0)
		colors := cfb.U32(body, 32)
		if bits := cfb.U16(body, 14); colors == 0 && bits <= 8 {
			colors = 1 << bits
		}
		start := 14 + header + colors*4
		if header == 40 && cfb.U32(body, 16) == 3 {
			start += 12
		}
		head := []byte{'B', 'M', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		binary.LittleEndian.PutUint32(head[2:], uint32(14+len(body)))
		binary.LittleEndian.PutUint32(head[10:], uint32(start))
		body = append(head, body...)
	}
	if !sound(body) {
		return nil, ""
	}
	return body, kind
}

// metafile unpacks a drawing that is stored as commands, nil when it is broken.
func metafile(r Record, twoNames bool) []byte {
	at := 16
	if twoNames {
		at = 32
	}
	head := cfb.Cut(r.Body, at, 34)
	if head == nil {
		return nil
	}
	body := r.Body[at+34:]
	if head[32] != 0 { // not compressed
		return body
	}
	z, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	out, _ := io.ReadAll(io.LimitReader(z, maxMetafile))
	return out
}

const maxMetafile = 32 << 20

// sound tells whether a picture has a size that can be drawn.
func sound(data []byte) bool {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && size.Width*size.Height <= 50_000_000
}

// Stored is a blip, or an entry of the picture store that holds one or names its
// place in delay: the stream of Word's text, or PowerPoint's "Pictures".
func Stored(r Record, delay []byte) ([]byte, string) {
	if r.Kind != 0xF007 {
		return Blip(r)
	}
	inner := cfb.Cut(r.Body, 36, len(r.Body)-36)
	if name := cfb.U8(r.Body, 33); name < len(inner) {
		if len(inner)-name >= 8 {
			return Blip(First(inner[name:]))
		}
	}
	at := cfb.U32(r.Body, 28)
	size := cfb.U32(delay, at+4)
	if b := cfb.Cut(delay, at, size+8); b != nil {
		return Blip(First(b))
	}
	return nil, ""
}
