package msppt

import (
	"encoding/binary"
	"testing"
	"time"
)

// Four thousand saves that all name one directory of a million slides.
func TestDirectoryNamedByEverySave(t *testing.T) {
	le := binary.LittleEndian
	head := func(kind, size int) []byte {
		return le.AppendUint32([]byte{0, 0, byte(kind), byte(kind >> 8)}, uint32(size))
	}
	stream := make([]byte, 8)
	directory := len(stream)
	stream = append(stream, head(rtPersistDirectory, 4*1001*1000)...)
	for i := range 1000 {
		stream = append(stream, make([]byte, 4*1001)...)
		le.PutUint32(stream[len(stream)-4*1001:], uint32(1000<<20|i*1000))
	}
	last := 0
	for range 4000 {
		at := len(stream)
		stream = append(append(stream, head(rtUserEdit, 28)...), make([]byte, 28)...)
		le.PutUint32(stream[at+8+8:], uint32(last))
		le.PutUint32(stream[at+8+12:], uint32(directory))
		last = at
	}
	user := make([]byte, 20)
	le.PutUint32(user[16:], uint32(last))
	start := time.Now()
	func() {
		defer func() { recover() }()
		(&ppt{stream: stream, user: user}).persist()
	}()
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("took %v", took)
	}
}
