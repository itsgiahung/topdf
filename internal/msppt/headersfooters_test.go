package msppt

import (
	"testing"
)

// hfRecord builds one PowerPoint record: options word, type, length, body.
func hfRecord(ver, inst, typ int, body []byte) []byte {
	out := make([]byte, 8+len(body))
	le.PutUint16(out[0:], uint16(ver&15|inst<<4))
	le.PutUint16(out[2:], uint16(typ))
	le.PutUint32(out[4:], uint32(len(body)))
	copy(out[8:], body)
	return out
}

// hfCString builds a CString record (4026): UTF-16 characters, null-terminated.
func hfCString(inst int, text string) []byte {
	out := make([]byte, 2*len(text)+2)
	for i, c := range text {
		le.PutUint16(out[i*2:], uint16(c))
	}
	return hfRecord(0, inst, 4026, out)
}

// TestHeaderFooterOfReadsAllTexts gives a HeadersFooters container whose atom
// mask sets the date, the header and the footer at once, each with its own
// CString: all three must be read, not just the first flag that matches.
func TestHeaderFooterOfReadsAllTexts(t *testing.T) {
	atom := make([]byte, 4)
	le.PutUint16(atom[2:], 0x04|0x10|0x20)
	body := hfRecord(0, 0, 4058, atom)
	body = append(body, hfCString(0, "The date")...)
	body = append(body, hfCString(1, "The header")...)
	body = append(body, hfCString(2, "The footer")...)
	doc := hfRecord(15, 0, rtDocument, hfRecord(15, 3, 4057, body))
	p := &ppt{scheme: defaultScheme}
	hf := p.headerFooterOf(record{typ: rtDocument, body: doc}, nil, 3)
	if hf.date != "The date" || hf.header != "The header" || hf.footer != "The footer" {
		t.Errorf("date=%q header=%q footer=%q, want all three", hf.date, hf.header, hf.footer)
	}
}
