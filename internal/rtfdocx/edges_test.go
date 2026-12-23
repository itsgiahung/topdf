package rtfdocx

import (
	"strings"
	"testing"
)

func TestHeadersOfFacingAndTitlePages(t *testing.T) {
	out := convert(t, `{\rtf1\facingp\sectd\titlepg{\headerl left}{\headerr right}{\headerf cover}{\footer every}text\par}`)
	doc := body(t, out)
	for _, s := range []string{`<w:headerReference w:type="even"`, `<w:headerReference w:type="default"`,
		`<w:headerReference w:type="first"`, `<w:footerReference w:type="default"`, `<w:footerReference w:type="even"`, `<w:titlePg/>`} {
		if !strings.Contains(doc, s) {
			t.Errorf("missing %s in %s", s, doc)
		}
	}
	for _, s := range []string{"left", "right", "cover", "every"} {
		if name := partWith(t, out, ">"+s+"<"); name == "" || name == "word/document.xml" {
			t.Errorf("%s is in %q", s, name)
		}
	}
	if !strings.Contains(part(t, out, "word/settings.xml"), "<w:evenAndOddHeaders/>") {
		t.Error("odd and even pages do not differ")
	}
	// Facing pages with a right header only: the left ones stay bare.
	out = convert(t, `{\rtf1\facingp{\headerr right}text\par}`)
	if !strings.Contains(part(t, out, "word/settings.xml"), "<w:evenAndOddHeaders/>") || strings.Contains(body(t, out), `w:type="even"`) {
		t.Error("the right header would print on left pages")
	}
}

func TestEndnote(t *testing.T) {
	out := convert(t, `{\rtf1 body{\super\chftn}{\footnote\ftnalt \pard{\super\chftn} at the end}\par}`)
	if got := partWith(t, out, "at the end"); got != "word/endnotes.xml" {
		t.Errorf("the note is in %q", got)
	}
	if !strings.Contains(body(t, out), "<w:endnoteReference") {
		t.Error("no mark for the endnote")
	}
}

func TestNoteInNote(t *testing.T) {
	out := convert(t, `{\rtf1 a{\footnote outer {\footnote inner} end}b{\footnote second}\par}`)
	notes := part(t, out, "word/footnotes.xml")
	for _, id := range []string{"1", "2", "3"} {
		if n := strings.Count(notes, `<w:footnote w:id="`+id+`"`); n != 1 {
			t.Errorf("note %s is there %d times", id, n)
		}
	}
}
