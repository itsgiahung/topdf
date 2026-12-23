package msdoc

import (
	"bytes"
	"testing"
	"time"
)

func TestManyEmptyDrawings(t *testing.T) {
	for name, art := range map[string][]byte{
		"drawings":   bytes.Repeat([]byte{0, 15, 0, 2, 0xF0, 0, 0, 0, 0}, 400_000),
		"properties": append([]byte{0, 15, 0, 2, 0xF0, 0, 0, 0x40, 0, 15, 0, 4, 0xF0, 0, 0, 0x40, 0}, bytes.Repeat([]byte{0xF3, 0xFF, 0x0B, 0xF0, 0, 0, 0, 0}, 400_000)...),
	} {
		d := &doc{table: append(make([]byte, 8), art...), main: make([]byte, 154+93*8)}
		copy(d.table, []byte{15, 0, 0, 0xF0, 0, 0, 0, 0})
		le.PutUint32(d.main[154+50*8+4:], uint32(len(d.table)))
		start := time.Now()
		func() {
			defer func() { recover() }()
			d.shapes()
		}()
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%s: took %v", name, took)
		}
	}
}
