package cfb

import (
	"encoding/binary"
	"runtime"
	"testing"
)

// bomb is a file of 4 MB in which every table points at the same sectors again.
func bomb(kind string) []byte {
	b := make([]byte, 4<<20)
	copy(b, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	put := func(at int, v uint32) { binary.LittleEndian.PutUint32(b[at:], v) }
	binary.LittleEndian.PutUint16(b[30:], 9)
	for i := range 109 {
		put(76+i*4, 0) // sector 0 is the FAT
	}
	put(68, 0xFFFFFFFF)
	put(48, 1)          // the folder starts in sector 1
	put(60, 0xFFFFFFFF) // no small streams
	if kind == "tables" {
		put(68, 2)
		for i := range 128 {
			put(3*512+i*4, 0)
		}
		put(3*512+127*4, 2) // and follows itself
		for i := range 128 {
			put(512+i*4, 0xFFFFFFFE)
		}
		return b
	}
	// The folder is all sectors one after another, each entry a stream that is the whole file.
	sectors := len(b)/512 - 1
	for i := range 109 {
		put(76+i*4, uint32(sectors-109+i))
	}
	for n := range min(sectors, 109*128) {
		put((sectors-109+1)*512+n*4, uint32(n+1))
	}
	for e := range 20000 {
		at := 2*512 + e*128
		b[at+64], b[at+66] = 4, 2
		b[at], b[at+1] = byte(e), byte(e>>8)
		put(at+68, uint32(e+1))
		put(at+72, 0xFFFFFFFF)
		put(at+76, 1)
		put(at+116, 1)
		put(at+120, uint32(len(b)-1))
	}
	return b
}

func TestSmallFileStaysSmall(t *testing.T) {
	for _, kind := range []string{"tables", "streams"} {
		data := bomb(kind)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		Streams(data)
		runtime.ReadMemStats(&after)
		if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 200 {
			t.Errorf("%s: a file of 4 MB took %d MB", kind, used)
		}
	}
}
