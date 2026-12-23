package msppt

import (
	"bytes"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// The record types of [MS-PPT] that are read here, by number.
const (
	rtDocument         = 1000
	rtSlide            = 1006
	rtSlideAtom        = 1007
	rtMainMaster       = 1016
	rtSlidePersist     = 1011
	rtShowSlideInfo    = 0x03F9
	rtPersistDirectory = 6002
	rtTextChars        = 4000
	rtTextBytes        = 4008
	rtOutlineRef       = 3998
	rtStyleTextProp    = 4001
	rtTextRuler        = 4006
	rtTextHeader       = 3999
	rtUserEdit         = 4085
	rtSlideListText    = 4080
	rtMasterStyle      = 4003
	rtFontName         = 4023
	rtColorScheme      = 2032
	rtDateTime         = 4087
	rtSlideNumber      = 4056
)

const containerVersion = 15

// record is one item of a PowerPoint stream.
type record struct {
	off       int // where it starts, in the data it was read from
	ver, inst int
	typ       int
	body      []byte
}

// split reads the records of data; a last one that is cut short is dropped.
func split(data []byte) []record {
	var out []record
	for at := 0; len(data)-at >= 8; {
		size := cfb.U32(data, at+4)
		body := cfb.Cut(data, at+8, size)
		if body == nil {
			break
		}
		head := cfb.U16(data, at)
		out = append(out, record{at, head & 15, head >> 4, cfb.U16(data, at+2), body})
		at += 8 + size
	}
	return out
}

// roundTrip tells whether a container holds a newer format, where the records of
// PowerPoint 97 are not.
func roundTrip(typ int) bool { return typ >= 1053 && typ <= 1064 }

// walk visits every record inside body, children after their parent.
func (p *ppt) walk(body []byte, depth int, visit func(record)) {
	p.spend(len(body) / 8)
	if depth > 12 {
		return
	}
	for _, r := range split(body) {
		visit(r)
		if r.ver == containerVersion && !roundTrip(r.typ) {
			p.walk(r.body, depth+1, visit)
		}
	}
}

// first gives the first record inside body of a type.
func (p *ppt) first(body []byte, typ int) (record, bool) {
	var found record
	ok := false
	p.walk(body, 0, func(r record) {
		if !ok && r.typ == typ {
			found, ok = r, true
		}
	})
	return found, ok
}

// at reads the record that starts at an offset of the document stream.
func (p *ppt) at(off int) (record, bool) {
	if off < 0 || off > len(p.stream)-8 {
		return record{}, false
	}
	body := cfb.Cut(p.stream, off+8, cfb.U32(p.stream, off+4))
	if body == nil {
		return record{}, false
	}
	head := cfb.U16(p.stream, off)
	return record{off, head & 15, head >> 4, cfb.U16(p.stream, off+2), body}, true
}

// mergePersist adds a persist directory to a mapping of persist id to offset.
func mergePersist(m map[int]int, body []byte, newestFirst bool) bool {
	for at := 0; at < len(body); {
		if at > len(body)-4 {
			return false
		}
		info := cfb.U32(body, at)
		at += 4
		count, first := info>>20, info&0xFFFFF
		if count == 0 || count > (len(body)-at)/4 {
			return false
		}
		for i := range count {
			v := cfb.U32(body, at)
			at += 4
			if _, seen := m[first+i]; newestFirst && seen {
				continue
			}
			m[first+i] = v
		}
	}
	return true
}

// lastEdit is where the newest UserEditAtom is: the file names it, or it is the
// last one that looks whole.
func (p *ppt) lastEdit() int {
	if len(p.user) >= 20 {
		if off := cfb.U32(p.user, 16); off != 0 {
			return off
		}
	}
	signature := []byte{0xF5, 0x0F} // the record type, little endian
	latest := 0
	for pos := 2; pos < len(p.stream)-2; {
		i := bytes.Index(p.stream[pos:], signature)
		if i < 0 {
			break
		}
		pos += i
		off := pos - 2
		if cfb.U16(p.stream, off)&15 == 0 && off <= len(p.stream)-8 {
			if size := cfb.U32(p.stream, off+4); (size == 28 || size == 32) && size <= len(p.stream)-off-8 {
				latest = max(latest, off)
			}
		}
		pos += 2
	}
	return latest
}

// persist maps every persist id to the offset of the record it names, across the
// saves a file has been through.
func (p *ppt) persist() map[int]int {
	if off := p.lastEdit(); off != 0 {
		if m, ok := p.chain(off); ok {
			return m
		}
	}
	m := map[int]int{}
	for _, r := range split(p.stream) {
		if r.typ == rtPersistDirectory {
			mergePersist(m, r.body, false)
		}
	}
	return m
}

// chain follows the UserEditAtom records back through the saves of a file.
func (p *ppt) chain(editOff int) (map[int]int, bool) {
	m := map[int]int{}
	seen := map[int]bool{}
	for editOff != 0 {
		if seen[editOff] || len(seen) >= 4096 {
			return nil, false
		}
		seen[editOff] = true
		edit, ok := p.at(editOff)
		if !ok || edit.typ != rtUserEdit || (len(edit.body) != 28 && len(edit.body) != 32) {
			return nil, false
		}
		dir, ok := p.at(cfb.U32(edit.body, 12))
		p.spend(len(dir.body)) // many saves may name one directory
		if !ok || dir.typ != rtPersistDirectory || !mergePersist(m, dir.body, true) {
			return nil, false
		}
		editOff = cfb.U32(edit.body, 8)
	}
	return m, true
}

// entries reads a list of slides or of masters: the persist id it names and the
// id that stays the same across saves.
func (p *ppt) entries(document record, instance int) [][2]int {
	var out [][2]int
	p.walk(document.body, 0, func(r record) {
		if r.typ != rtSlideListText || r.inst != instance {
			return
		}
		for _, e := range split(r.body) {
			if e.typ != rtSlidePersist || len(e.body) < 12 || cfb.U32(e.body, 0) == 0 {
				continue
			}
			id := 0
			if len(e.body) >= 16 {
				id = cfb.U32(e.body, 12)
			}
			if instance == 1 && id == 0 {
				continue
			}
			out = append(out, [2]int{cfb.U32(e.body, 0), id})
		}
	})
	return out
}

// masterID is the master a slide names, 0 for none.
func (p *ppt) masterID(slide record) int {
	id := 0
	if atom, ok := p.first(slide.body, rtSlideAtom); ok && len(atom.body) >= 16 {
		id = cfb.U32(atom.body, 12)
	}
	return id
}

// size gives the size of a slide in the units of drawings, 1/576 inch.
func (p *ppt) size(document record) (int, int) {
	atom, ok := p.first(document.body, 1001)
	if !ok || len(atom.body) < 8 {
		return 5760, 4320
	}
	width, height := cfb.U32(atom.body, 0), cfb.U32(atom.body, 4)
	if width == 0 || height == 0 || width > 100000 || height > 100000 {
		return 5760, 4320
	}
	return width, height
}

// omitTitlePlace tells whether the file asks for a title place to be left out.
func (p *ppt) omitTitlePlace(document record) bool {
	atom, ok := p.first(document.body, 1001)
	return ok && len(atom.body) >= 38 && atom.body[37] != 0
}

// inheritsMasterObjects tells whether a slide shows the objects of its master.
func (p *ppt) inheritsMasterObjects(slide record) bool {
	atom, ok := p.first(slide.body, rtSlideAtom)
	return !ok || len(atom.body) < 22 || cfb.U16(atom.body, 20)&1 != 0
}
