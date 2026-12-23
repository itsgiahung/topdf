package msxls

import (
	"runtime"
	"testing"
	"time"
)

// cost runs f on a crafted input and fails when it takes what no print job may.
func cost(t *testing.T, f func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	f()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; took > 8*time.Second || used > 6000 {
		t.Errorf("took %v and %d MB", took, used)
	}
}

func workbookOf(sheets int, globals [][]byte, sheet ...[]byte) []byte {
	build := func(at int) []byte {
		all := append([][]byte{bofRecord(0x0600)}, globals...)
		for range sheets {
			all = append(all, boundSheetRecord(uint32(at), 0, "S"))
		}
		return buildStream(append(all, eofRecord())...)
	}
	head := build(len(build(0)))
	return append(append(head, sheetBof()...), append(buildStream(sheet...), eofRecord()...)...)
}

func TestBombs(t *testing.T) {
	blanks := make([][]byte, 256*8)
	for i := range blanks {
		body := make([]byte, 4+256*2+2)
		le.PutUint16(body, uint16(i))
		le.PutUint16(body[4+512:], 255)
		blanks[i] = recordOf(recMulBlank, body)
	}
	var widths, names [][]byte
	for range 200_000 {
		widths = append(widths, colInfoRecord(0, 255))
	}
	area := append(make([]byte, 14), 0, 'x', 0x25, 0, 0, 1, 0, 0, 0, 1, 0)
	area[3], area[4] = 1, 9
	for range 200_000 {
		names = append(names, recordOf(recName, area))
	}
	for name, stream := range map[string][]byte{
		"one sheet named 5000 times":  workbookOf(5000, nil, blanks...),
		"400000 sheets":               workbookOf(400_000, nil),
		"widths of all columns again": workbookOf(50, nil, widths...),
		"names in every sheet":        workbookOf(1000, names),
	} {
		t.Run(name, func(t *testing.T) { cost(t, func() { ToXlsx(stream) }) })
	}
}
