// Package cfb unpacks compound files ([MS-CFB]), the container of every Office
// file from before 2007, and reads the numbers inside them without ever going
// past the end: such files come from anybody.
package cfb

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

// ErrBroken is returned for a file that cannot be read.
var ErrBroken = errors.New("broken file")

var le = binary.LittleEndian

// Cut gives data[at:at+n], or nil when that is not all inside data.
func Cut(data []byte, at, n int) []byte {
	if at < 0 || n < 0 || at > len(data) || n > len(data)-at {
		return nil
	}
	return data[at : at+n]
}

// U8, U16, I16, U32 and I32 read a number, 0 past the end.
func U8(data []byte, at int) int {
	if b := Cut(data, at, 1); b != nil {
		return int(b[0])
	}
	return 0
}

func U16(data []byte, at int) int {
	if b := Cut(data, at, 2); b != nil {
		return int(le.Uint16(b))
	}
	return 0
}

func I16(data []byte, at int) int { return int(int16(U16(data, at))) }

func U32(data []byte, at int) int {
	if b := Cut(data, at, 4); b != nil {
		return int(le.Uint32(b))
	}
	return 0
}

func I32(data []byte, at int) int { return int(int32(U32(data, at))) }

// UTF16 decodes little-endian text.
func UTF16(data []byte) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = le.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}

// Streams unpacks a compound file into its streams by lower-case name.
func Streams(data []byte) (map[string][]byte, error) {
	if len(data) < 512 || string(data[:8]) != "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
		return nil, ErrBroken
	}
	shift := U16(data, 30)
	if shift != 9 && shift != 12 {
		return nil, ErrBroken
	}
	size := 1 << shift
	limit := len(data)/size + 1 // no table or chain is longer than the file has sectors
	sector := func(n int) []byte {
		at := (n + 1) * size
		if at < 0 || at >= len(data) {
			return nil
		}
		return data[at:min(at+size, len(data))] // the last one may be cut short
	}

	var fat []int
	table := func(n int) {
		s := sector(n)
		for i := 0; i+4 <= len(s) && len(fat) < limit; i += 4 {
			fat = append(fat, U32(s, i))
		}
	}
	used := func(n int) bool { return n >= 0 && uint32(n) < 0xFFFFFFFA } // the rest are not sector numbers
	for i := range 109 {
		if n := U32(data, 76+i*4); used(n) {
			table(n)
		}
	}
	for n, i := U32(data, 68), 0; used(n) && i < limit && len(fat) < limit; i++ {
		s := sector(n)
		for j := 0; j+8 <= len(s); j += 4 {
			if m := U32(s, j); used(m) {
				table(m)
			}
		}
		n = -1
		if len(s) == size {
			n = U32(s, size-4)
		}
	}
	chain := func(n, length int) []byte {
		var out []byte
		for i := 0; used(n) && i < limit && len(out) < length; i++ {
			out = append(out, sector(n)...)
			if n >= len(fat) {
				break
			}
			n = fat[n]
		}
		return out
	}

	dir := chain(U32(data, 48), len(data))
	if len(dir) < 128 {
		return nil, ErrBroken
	}
	mini, miniFAT := chain(U32(dir, 116), len(data)), chain(U32(data, 60), len(data))
	small := func(n, length int) []byte {
		var out []byte
		for len(out) < length && used(n) {
			s := Cut(mini, n*64, 64)
			if s == nil {
				break
			}
			out = append(out, s...)
			if n*4 >= len(miniFAT) {
				break
			}
			n = U32(miniFAT, n*4)
		}
		return out
	}
	found := map[string][]byte{}
	// The entries of a folder form a tree. Folders inside are left alone: they
	// hold embedded documents, which use the same names.
	seen := map[int]bool{}
	next := []int{U32(dir, 76)}
	room := 2 * len(data) // streams never share sectors in a good file
	for len(next) > 0 {
		n := next[len(next)-1]
		next = next[:len(next)-1]
		entry := Cut(dir, n*128, 128)
		if entry == nil || seen[n] {
			continue
		}
		seen[n] = true
		next = append(next, U32(entry, 68), U32(entry, 72))
		start, length := U32(entry, 116), U32(entry, 120)
		if entry[66] != 2 || length > len(data) {
			continue
		}
		var body []byte
		if length < 4096 {
			body = small(start, length)
		} else {
			body = chain(start, length)
		}
		if room -= len(body); room < 0 {
			return nil, ErrBroken
		}
		name := strings.TrimRight(UTF16(entry[:min(64, U16(entry, 64)&^1)]), "\x00")
		found[strings.ToLower(name)] = body[:min(length, len(body))]
	}
	return found, nil
}
