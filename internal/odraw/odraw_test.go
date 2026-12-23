package odraw

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"image/png"
	"testing"
)

var le = binary.LittleEndian

// record builds one drawing record: a 2-byte option word, a 2-byte kind and a
// 4-byte length, then the body.
func record(ver, inst int, kind int, body []byte) []byte {
	d := make([]byte, 8+len(body))
	le.PutUint16(d[0:], uint16(ver&15|inst<<4))
	le.PutUint16(d[2:], uint16(kind))
	le.PutUint32(d[4:], uint32(len(body)))
	copy(d[8:], body)
	return d
}

func TestRecords(t *testing.T) {
	// Two records: one empty, one with a body.
	data := append(record(0, 1, 0xF004, nil), record(0, 2, 0xF00A, []byte("abc"))...)
	recs := Records(data)
	if len(recs) != 2 {
		t.Fatalf("got %d records", len(recs))
	}
	if recs[0].Kind != 0xF004 || recs[0].Instance != 1 || len(recs[0].Body) != 0 {
		t.Errorf("first: %+v", recs[0])
	}
	if recs[1].Kind != 0xF00A || recs[1].Instance != 2 || string(recs[1].Body) != "abc" {
		t.Errorf("second: %+v", recs[1])
	}
}

// TestRecordsWrongLength gives a record a length past the end of the data;
// the body is cut short, not read out of bounds.
func TestRecordsWrongLength(t *testing.T) {
	// The record says its body is 100 bytes but only 3 follow.
	data := record(0, 0, 0xF004, []byte("abc"))
	le.PutUint32(data[4:], 100)
	recs := Records(data)
	if len(recs) != 1 {
		t.Fatalf("got %d records", len(recs))
	}
	if string(recs[0].Body) != "abc" {
		t.Errorf("body is %q, want %q", recs[0].Body, "abc")
	}
}

// TestRecordsCutShort gives less than 8 bytes; there is no record at all.
func TestRecordsCutShort(t *testing.T) {
	if recs := Records([]byte{1, 2, 3}); len(recs) != 0 {
		t.Errorf("got %d records from 3 bytes", len(recs))
	}
	if recs := Records(nil); len(recs) != 0 {
		t.Errorf("got %d records from nil", len(recs))
	}
}

// TestWalkNesting builds containers nested past the limit of 12 and checks
// that Walk stops descending.
func TestWalkNesting(t *testing.T) {
	// Build 20 levels of containers, each holding the next.
	data := record(0, 0, 0xF001, []byte("leaf"))
	for range 20 {
		data = record(15, 0, 0xF002, data) // ver 15 = container
	}
	depth := 0
	deepest := 0
	Walk(data, 0, func(r Record) {
		depth++
		if depth > deepest {
			deepest = depth
		}
	})
	// Walk starts at depth 0 and recurses while depth < 12, so it visits at
	// most 13 levels (0 to 12) plus the records inside them.
	if deepest > 14 {
		t.Errorf("walked %d levels deep, limit is about 13", deepest)
	}
}

// TestWalkVisitsAll checks that Walk sees every record in a simple tree.
func TestWalkVisitsAll(t *testing.T) {
	inner := record(0, 0, 0xF004, nil)
	outer := record(15, 0, 0xF002, inner)
	var kinds []int
	Walk(outer, 0, func(r Record) { kinds = append(kinds, r.Kind) })
	if len(kinds) != 2 || kinds[0] != 0xF002 || kinds[1] != 0xF004 {
		t.Errorf("got kinds %v", kinds)
	}
}

// pngImage returns a small valid PNG.
func pngImage() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestBlipPNG(t *testing.T) {
	png := pngImage()
	// A PNG blip: kind 0xF01E, instance 0x6E0 (no extra UID), 17 bytes of
	// header before the image.
	body := make([]byte, 17)
	body = append(body, png...)
	r := Record{Kind: 0xF01E, Instance: 0x6E0, Body: body}
	data, kind := Blip(r)
	if kind != "png" {
		t.Errorf("kind is %q", kind)
	}
	if !bytes.Equal(data, png) {
		t.Errorf("data differs: %d bytes vs %d", len(data), len(png))
	}
}

func TestBlipUnknownKind(t *testing.T) {
	r := Record{Kind: 0xF999, Body: []byte("something")}
	if data, kind := Blip(r); data != nil || kind != "" {
		t.Errorf("got %d bytes, kind %q", len(data), kind)
	}
}

func TestBlipShortBody(t *testing.T) {
	// A PNG blip needs 17 bytes of header; give it fewer.
	r := Record{Kind: 0xF01E, Instance: 0x6E0, Body: []byte("short")}
	if data, kind := Blip(r); data != nil || kind != "" {
		t.Errorf("got %d bytes, kind %q", len(data), kind)
	}
}

func TestBlipBrokenImage(t *testing.T) {
	// A PNG blip whose image bytes are garbage.
	body := make([]byte, 17)
	body = append(body, []byte("not a png")...)
	r := Record{Kind: 0xF01E, Instance: 0x6E0, Body: body}
	if data, kind := Blip(r); data != nil || kind != "" {
		t.Errorf("got %d bytes, kind %q", len(data), kind)
	}
}

// TestMetafileCompressed builds a compressed metafile that unpacks to more
// than maxMetafile bytes; the result must be cut at the limit.
func TestMetafileCompressed(t *testing.T) {
	// A metafile record: kind 0xF01A (EMF), instance not 0x3D5 so the header
	// is at offset 16. The compression flag is at head[32] within the 34-byte
	// header; 0 means compressed.
	header := make([]byte, 34)
	header[32] = 0 // compressed

	// Compress more than maxMetafile bytes of zeros.
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	z.Write(make([]byte, maxMetafile+1024))
	z.Close()

	body := make([]byte, 16) // the 16 bytes before the header
	body = append(body, header...)
	body = append(body, compressed.Bytes()...)

	r := Record{Kind: 0xF01A, Instance: 0, Body: body}
	out := metafile(r, false)
	if len(out) > maxMetafile {
		t.Errorf("unpacked %d bytes, limit is %d", len(out), maxMetafile)
	}
	if len(out) == 0 {
		t.Error("got nothing")
	}
}

// TestMetafileUncompressed keeps the body as it is when the flag says so.
func TestMetafileUncompressed(t *testing.T) {
	header := make([]byte, 34)
	header[32] = 1 // not compressed
	payload := []byte("metafile data")
	body := make([]byte, 16)
	body = append(body, header...)
	body = append(body, payload...)
	r := Record{Kind: 0xF01A, Instance: 0, Body: body}
	out := metafile(r, false)
	if !bytes.Equal(out, payload) {
		t.Errorf("got %q", out)
	}
}

func TestMetafileShortBody(t *testing.T) {
	r := Record{Kind: 0xF01A, Body: []byte("too short")}
	if out := metafile(r, false); out != nil {
		t.Errorf("got %d bytes", len(out))
	}
}

func TestMetafileBadZlib(t *testing.T) {
	header := make([]byte, 34)
	header[32] = 0 // compressed
	body := make([]byte, 16)
	body = append(body, header...)
	body = append(body, []byte("not zlib data")...)
	r := Record{Kind: 0xF01A, Instance: 0, Body: body}
	if out := metafile(r, false); out != nil {
		t.Errorf("got %d bytes", len(out))
	}
}

func TestStoredBlip(t *testing.T) {
	// Stored with a kind that is not 0xF007 just calls Blip.
	png := pngImage()
	body := make([]byte, 17)
	body = append(body, png...)
	r := Record{Kind: 0xF01E, Instance: 0x6E0, Body: body}
	data, kind := Stored(r, nil)
	if kind != "png" || !bytes.Equal(data, png) {
		t.Errorf("got kind %q, %d bytes", kind, len(data))
	}
}

func TestStoredFromDelay(t *testing.T) {
	// A 0xF007 record names a place in the delay stream (PowerPoint's
	// "Pictures"). The record holds the offset at byte 28; the delay stream
	// holds a record at that offset.
	png := pngImage()
	inner := record(0, 0x6E0, 0xF01E, append(make([]byte, 17), png...))

	// The delay stream: 8 bytes of header before the record.
	delay := make([]byte, 8)
	delay = append(delay, inner...)

	// The 0xF007 record: 36 bytes of header, then the offset at byte 28.
	body := make([]byte, 36)
	le.PutUint32(body[28:], 8) // the record starts at offset 8 in delay
	r := Record{Kind: 0xF007, Body: body}
	data, kind := Stored(r, delay)
	if kind != "png" || !bytes.Equal(data, png) {
		t.Errorf("got kind %q, %d bytes", kind, len(data))
	}
}

func TestStoredBadOffset(t *testing.T) {
	body := make([]byte, 36)
	le.PutUint32(body[28:], 1<<30) // offset past the end
	r := Record{Kind: 0xF007, Body: body}
	if data, kind := Stored(r, []byte("short")); data != nil || kind != "" {
		t.Errorf("got %d bytes, kind %q", len(data), kind)
	}
}

func TestPresets(t *testing.T) {
	if Presets[1] != "rect" || Presets[3] != "ellipse" || Presets[20] != "line" {
		t.Error("common presets missing")
	}
	if _, ok := Presets[0]; ok {
		t.Error("kind 0 should not have a preset")
	}
}

// TestRecordsRandom gives Records random bytes; none may panic.
func TestRecordsRandom(t *testing.T) {
	for _, size := range []int{0, 1, 7, 8, 9, 100, 1000} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i * 31)
		}
		_ = Records(data)
	}
	// A record that claims a huge body.
	data := record(0, 0, 0xF004, nil)
	le.PutUint32(data[4:], 1<<30)
	_ = Records(data)
	// Nested containers, each claiming the next.
	deep := record(15, 0, 0xF002, nil)
	for range 100 {
		deep = record(15, 0, 0xF002, deep)
	}
	Walk(deep, 0, func(Record) {})
}

// TestBlipRandom gives Blip random records; none may panic.
func TestBlipRandom(t *testing.T) {
	kinds := []int{0xF01A, 0xF01B, 0xF01D, 0xF01E, 0xF01F, 0xF029, 0xF02A, 0xF007, 0xF004}
	for _, kind := range kinds {
		for _, size := range []int{0, 1, 16, 17, 33, 34, 50, 100, 1000} {
			body := make([]byte, size)
			for i := range body {
				body[i] = byte(i * 17)
			}
			r := Record{Kind: kind, Instance: size, Body: body}
			_, _ = Blip(r)
			_, _ = Stored(r, body)
		}
	}
}

// TestSoundHugeImage checks that an image with huge dimensions is rejected.
func TestSoundHugeImage(t *testing.T) {
	// A PNG header that claims 10000x10000 pixels.
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	png.Encode(&buf, img)
	data := buf.Bytes()
	// Patch the IHDR width and height to 10000 each (offsets 16 and 20).
	binary.BigEndian.PutUint32(data[16:], 10000)
	binary.BigEndian.PutUint32(data[20:], 10000)
	if sound(data) {
		t.Error("10000x10000 image accepted")
	}
}

func TestSoundValid(t *testing.T) {
	if !sound(pngImage()) {
		t.Error("valid PNG rejected")
	}
	if sound([]byte("garbage")) {
		t.Error("garbage accepted")
	}
	if sound(nil) {
		t.Error("nil accepted")
	}
}

// TestMetafileTwoNames checks the two-name variant (instance 0x3D5 for EMF),
// where the header starts at offset 32 instead of 16.
func TestMetafileTwoNames(t *testing.T) {
	header := make([]byte, 34)
	header[32] = 1 // not compressed
	payload := []byte("data")
	body := make([]byte, 32) // two names: header starts at 32
	body = append(body, header...)
	body = append(body, payload...)
	r := Record{Kind: 0xF01A, Instance: 0x3D5, Body: body}
	out := metafile(r, true)
	if !bytes.Equal(out, payload) {
		t.Errorf("got %q", out)
	}
	// With one name (at=16), the same body gives a different result.
	out = metafile(r, false)
	if bytes.Equal(out, payload) {
		t.Error("one-name and two-name gave the same result")
	}
}

// TestWalkDepthExactly checks the boundary: depth 12 is walked, depth 13 is not.
func TestWalkDepthExactly(t *testing.T) {
	// Build exactly 13 levels of nesting.
	data := record(0, 0, 0xF004, []byte("x"))
	for range 13 {
		data = record(15, 0, 0xF002, data)
	}
	count := 0
	Walk(data, 0, func(Record) { count++ })
	// 13 containers + 1 leaf = 14 records at depths 0..13, but Walk stops
	// recursing at depth 12, so the leaf at depth 13 is not visited.
	// Actually: Walk(data, 0, ...) visits the outer container (depth 0),
	// then recurses into its body at depth 1, and so on. At depth 12 it
	// still recurses (depth < 12 is false at depth 12, so it does NOT
	// recurse). So records at depth 0..12 are visited: 13 containers.
	// The leaf is at depth 13 and is not visited.
	if count != 13 {
		t.Errorf("visited %d records, want 13", count)
	}
}

// An arc without numbers of its own is the upper right quarter of an ellipse.
func TestArc(t *testing.T) {
	p := Arc(nil, nil)
	if last := p.Steps[len(p.Steps)-1].Pts[2]; p.Steps[0].Pts[0] != [2]int{0, 0} || last != [2]int{21600, 21600} {
		t.Errorf("from %v to %v", p.Steps[0].Pts[0], last)
	}
	if p := Arc(map[int]int{322: 0}, nil); p != nil {
		t.Error("an arc without a width")
	}
}
