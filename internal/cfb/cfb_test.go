package cfb

import (
	"strings"
	"testing"
)

// put32 writes a little-endian word at data[at].
func put32(data []byte, at int, v uint32) { le.PutUint32(data[at:], v) }

func put16(data []byte, at int, v uint16) { le.PutUint16(data[at:], v) }

// header builds the 512-byte head of a compound file with 512-byte sectors.
// fatAt lists the sectors that hold the FAT, dirAt the first directory sector.
func header(fatAt []int, dirAt int) []byte {
	d := make([]byte, 512)
	copy(d, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	put16(d, 30, 9) // 512-byte sectors
	put32(d, 48, uint32(dirAt))
	put32(d, 60, 0xFFFFFFFA) // no miniFAT
	put32(d, 68, 0xFFFFFFFA) // no DIFAT chain
	for i := range 109 {
		put32(d, 76+i*4, 0xFFFFFFFF)
	}
	for i, at := range fatAt {
		put32(d, 76+i*4, uint32(at))
	}
	return d
}

// dirEntry builds one 128-byte directory entry.
func dirEntry(name string, typ byte, left, right, child int, start int, size int) []byte {
	d := make([]byte, 128)
	for i, r := range name {
		le.PutUint16(d[i*2:], uint16(r))
	}
	put16(d, 64, uint16(len(name)*2+2))
	d[66] = typ
	put32(d, 68, uint32(left))
	put32(d, 72, uint32(right))
	put32(d, 76, uint32(child))
	put32(d, 116, uint32(start))
	put32(d, 120, uint32(size))
	return d
}

const (
	free      = 0xFFFFFFFF
	endChain  = 0xFFFFFFFE
	fatSector = 0xFFFFFFFD
)

// file joins the header with the sectors that follow it.
func file(head []byte, sectors ...[]byte) []byte {
	out := head
	for _, s := range sectors {
		padded := make([]byte, 512)
		copy(padded, s)
		out = append(out, padded...)
	}
	return out
}

// fat builds a FAT sector from its entries.
func fat(entries ...uint32) []byte {
	d := make([]byte, 512)
	for i := range 128 {
		put32(d, i*4, free)
	}
	for i, e := range entries {
		put32(d, i*4, e)
	}
	return d
}

// dir joins directory entries into one sector.
func dir(entries ...[]byte) []byte {
	var out []byte
	for _, e := range entries {
		out = append(out, e...)
	}
	return out
}

// bigStream returns data of at least 4096 bytes so the stream takes the
// regular FAT chain, not the mini stream.
func bigStream(text string) []byte {
	d := make([]byte, 4096)
	copy(d, text)
	return d
}

// minimal is a compound file with one stream "text" holding "abcd" followed
// by zeros, large enough to use the regular FAT.
// Sector 0 is the FAT, sector 1 the directory, sectors 2-9 the stream.
func minimal() []byte {
	head := header([]int{0}, 1)
	// FAT: 0=FAT, 1=directory, 2..8 -> next, 9=end
	fatEntries := make([]uint32, 10)
	fatEntries[0] = fatSector
	fatEntries[1] = endChain
	for i := 2; i < 9; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[9] = endChain
	fatSec := fat(fatEntries...)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("text", 2, free, free, free, 2, 4096),
	)
	parts := [][]byte{fatSec, dirSec}
	for i := 2; i < 10; i++ {
		parts = append(parts, bigStream("abcd"))
	}
	return file(head, parts...)
}

func TestCut(t *testing.T) {
	data := []byte("hello")
	if string(Cut(data, 1, 3)) != "ell" {
		t.Error("Cut(1,3)")
	}
	for _, bad := range [][2]int{{-1, 1}, {0, -1}, {6, 0}, {0, 6}, {5, 1}, {3, 3}} {
		if Cut(data, bad[0], bad[1]) != nil {
			t.Errorf("Cut(%d,%d) should be nil", bad[0], bad[1])
		}
	}
}

func TestNumbers(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	if U8(data, 0) != 1 || U8(data, 100) != 0 {
		t.Error("U8")
	}
	if U16(data, 0) != 0x0201 || U16(data, 100) != 0 {
		t.Error("U16")
	}
	if I16(data, 0) != 0x0201 {
		t.Error("I16")
	}
	neg := []byte{0xFF, 0xFF}
	if I16(neg, 0) != -1 {
		t.Error("I16 negative")
	}
	if U32(data, 0) != 0x04030201 || U32(data, 100) != 0 {
		t.Error("U32")
	}
	if I32(data, 4) != 0x08070605 {
		t.Error("I32")
	}
	neg32 := []byte{0xFF, 0xFF, 0xFF, 0xFF}
	if I32(neg32, 0) != -1 {
		t.Error("I32 negative")
	}
}

func TestUTF16(t *testing.T) {
	data := []byte{'A', 0, 'B', 0, 0x3D, 0xD8, 0x00, 0xDE} // A B and a surrogate pair
	if got := UTF16(data); got != "AB\U0001F600" {
		t.Errorf("got %q", got)
	}
	if got := UTF16([]byte{1, 2, 3}); got != "\u0201" {
		t.Errorf("odd length: got %q", got)
	}
}

func TestStreamsMinimal(t *testing.T) {
	streams, err := Streams(minimal())
	if err != nil {
		t.Fatal(err)
	}
	got := streams["text"]
	if len(got) != 4096 || string(got[:4]) != "abcd" {
		t.Errorf("got %d bytes starting %q", len(got), got[:min(4, len(got))])
	}
}

func TestStreamsBroken(t *testing.T) {
	if _, err := Streams(nil); err != ErrBroken {
		t.Error("empty")
	}
	if _, err := Streams(make([]byte, 512)); err != ErrBroken {
		t.Error("no signature")
	}
	bad := minimal()
	put16(bad, 30, 7) // wrong sector size
	if _, err := Streams(bad); err != ErrBroken {
		t.Error("wrong shift")
	}
	bad = minimal()
	put32(bad, 48, 100) // directory sector past the end
	if _, err := Streams(bad); err != ErrBroken {
		t.Error("directory past end")
	}
}

// TestStreamsFatLoop gives the FAT a cycle: sector 2 points to 3 and 3 back
// to 2. Reading the stream must stop, not hang.
func TestStreamsFatLoop(t *testing.T) {
	head := header([]int{0}, 1)
	fatSec := fat(fatSector, endChain, 3, 2) // 2 -> 3, 3 -> 2: a loop
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("loop", 2, free, free, free, 2, 4096),
	)
	data := file(head, fatSec, dirSec, bigStream("aaaa"), bigStream("bbbb"))
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	limit := (len(data)/512 + 1) * 512
	if got := len(streams["loop"]); got > limit {
		t.Errorf("chain gave %d bytes, limit is %d", got, limit)
	}
}

// TestStreamsSizePastEnd has a directory entry that claims a stream far
// larger than the file. It must be left out, not read past the end.
func TestStreamsSizePastEnd(t *testing.T) {
	head := header([]int{0}, 1)
	fatSec := fat(fatSector, endChain, endChain)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("huge", 2, free, free, free, 2, 1<<30),
	)
	data := file(head, fatSec, dirSec, bigStream("abcd"))
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := streams["huge"]; ok {
		t.Error("stream larger than the file was kept")
	}
}

// TestStreamsDirectoryCycle makes the directory entries point at each other:
// entry 1's right sibling is entry 2 and entry 2's left sibling is entry 1.
// The walk must visit each once and stop.
func TestStreamsDirectoryCycle(t *testing.T) {
	head := header([]int{0}, 1)
	// FAT: 0=FAT, 1=dir, 2..9=stream one, 10..17=stream two
	fatEntries := make([]uint32, 18)
	fatEntries[0] = fatSector
	fatEntries[1] = endChain
	for i := 2; i < 9; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[9] = endChain
	for i := 10; i < 17; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[17] = endChain
	fatSec := fat(fatEntries...)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("one", 2, free, 2, free, 2, 4096),  // right sibling is entry 2
		dirEntry("two", 2, 1, free, free, 10, 4096), // left sibling is entry 1: a cycle
	)
	parts := [][]byte{fatSec, dirSec}
	for i := 2; i < 18; i++ {
		parts = append(parts, bigStream("aaaa"))
	}
	data := file(head, parts...)
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(streams) != 2 {
		t.Errorf("got %d streams, want 2", len(streams))
	}
	if len(streams["one"]) != 4096 || len(streams["two"]) != 4096 {
		t.Errorf("got sizes %d and %d", len(streams["one"]), len(streams["two"]))
	}
}

// TestStreamsChildCycle makes an entry's child point back to itself.
func TestStreamsChildCycle(t *testing.T) {
	head := header([]int{0}, 1)
	fatEntries := make([]uint32, 10)
	fatEntries[0] = fatSector
	fatEntries[1] = endChain
	for i := 2; i < 9; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[9] = endChain
	fatSec := fat(fatEntries...)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("self", 2, free, free, 1, 2, 4096), // child is itself
	)
	parts := [][]byte{fatSec, dirSec}
	for i := 2; i < 10; i++ {
		parts = append(parts, bigStream("abcd"))
	}
	data := file(head, parts...)
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(streams["self"]) != 4096 {
		t.Errorf("got %d bytes", len(streams["self"]))
	}
}

// TestStreamsMiniStream exercises the small-stream path (under 4096 bytes),
// which reads through the miniFAT.
func TestStreamsMiniStream(t *testing.T) {
	head := header([]int{0}, 1)
	put32(head, 60, 3) // miniFAT is in sector 3
	fatSec := fat(fatSector, endChain, endChain, endChain)
	// The mini stream (sector 2) holds the small stream's data in 64-byte
	// mini sectors. The root entry names it.
	miniStream := make([]byte, 512)
	copy(miniStream, "tiny")
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, 2, 64),
		dirEntry("small", 2, free, free, free, 0, 4),
	)
	miniFAT := make([]byte, 512)
	for i := range 128 {
		put32(miniFAT, i*4, free)
	}
	put32(miniFAT, 0, endChain)
	data := file(head, fatSec, dirSec, miniStream, miniFAT)
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(streams["small"]) != "tiny" {
		t.Errorf("got %q", streams["small"])
	}
}

// TestStreamsNameCase checks that names are lower-cased.
func TestStreamsNameCase(t *testing.T) {
	head := header([]int{0}, 1)
	fatEntries := make([]uint32, 10)
	fatEntries[0] = fatSector
	fatEntries[1] = endChain
	for i := 2; i < 9; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[9] = endChain
	fatSec := fat(fatEntries...)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("WorkBook", 2, free, free, free, 2, 4096),
	)
	parts := [][]byte{fatSec, dirSec}
	for i := 2; i < 10; i++ {
		parts = append(parts, bigStream("abcd"))
	}
	data := file(head, parts...)
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := streams["workbook"]; !ok {
		t.Errorf("names are not lower-cased: %v", streams)
	}
}

// TestStreamsRandom gives Streams random bytes; none may panic.
func TestStreamsRandom(t *testing.T) {
	for _, size := range []int{0, 1, 100, 511, 512, 513, 1024, 4096} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i * 7)
		}
		_, _ = Streams(data)
	}
	data := make([]byte, 4096)
	copy(data, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	put16(data, 30, 9)
	for i := 32; i < len(data); i++ {
		data[i] = byte(i * 13)
	}
	_, _ = Streams(data)
}

// TestStreamsLongChain gives a chain that loops through every sector; it must
// terminate even then.
func TestStreamsLongChain(t *testing.T) {
	const sectors = 20
	head := header([]int{0}, 1)
	fatEntries := make([]uint32, sectors)
	fatEntries[0] = fatSector
	fatEntries[1] = endChain // directory
	for i := 2; i < sectors; i++ {
		fatEntries[i] = uint32(i + 1)
	}
	fatEntries[sectors-1] = 2 // the last points back: a long loop
	fatSec := fat(fatEntries...)
	dirSec := dir(
		dirEntry("Root Entry", 5, free, free, 1, endChain, 0),
		dirEntry("long", 2, free, free, free, 2, 4096),
	)
	parts := [][]byte{fatSec, dirSec}
	for i := 2; i < sectors; i++ {
		parts = append(parts, []byte(strings.Repeat("x", 512)))
	}
	data := file(head, parts...)
	streams, err := Streams(data)
	if err != nil {
		t.Fatal(err)
	}
	limit := (len(data)/512 + 1) * 512
	if got := len(streams["long"]); got > limit {
		t.Errorf("chain gave %d bytes, limit is %d", got, limit)
	}
}
