package docxpdf

import "github.com/tetratelabs/wazero/experimental"

// memory is what the program works in. It comes from the system and not from Go:
// room for the most it may use is set aside at once and costs nothing until it
// is used, growing copies nothing, and all of it goes back after a conversion.
type memory struct {
	room []byte
	used uint64
}

func allocate(_, limit uint64) experimental.LinearMemory {
	room, err := reserve(int(limit))
	if err != nil {
		return &memory{} // the program then fails to start
	}
	return &memory{room: room}
}

func (m *memory) Reallocate(size uint64) []byte {
	if size > uint64(len(m.room)) || size > m.used && commit(m.room[m.used:size]) != nil {
		if m.used == 0 {
			m.Free() // the program does not start, and wazero forgets this
		}
		return nil
	}
	m.used = max(m.used, size)
	return m.room[:size]
}

func (m *memory) Free() {
	if m.room != nil {
		release(m.room)
		m.room = nil
	}
}
