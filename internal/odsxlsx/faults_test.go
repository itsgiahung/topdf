package odsxlsx

import (
	"slices"
	"testing"
)

func TestGeneralAndSections(t *testing.T) {
	num := func(attr string) string { return `<number:number ` + attr + `/>` }
	maps := func(pairs ...string) string {
		out := ""
		for i := 0; i < len(pairs); i += 2 {
			out += `<style:map style:condition="value()` + pairs[i] + `" style:apply-style-name="` + pairs[i+1] + `"/>`
		}
		return out
	}
	style := func(kind, name, body string) string {
		return `<number:` + kind + `-style style:name="` + name + `">` + body + `</number:` + kind + `-style>`
	}
	group := `number:decimal-places="0" number:grouping="true"`
	auto := style("number", "G", num(`number:min-integer-digits="1"`)) +
		style("number", "P", num(group)) +
		style("number", "M", `<number:text>-</number:text>`+num(group)) +
		style("number", "Z", `<number:text>-</number:text>`) +
		style("number", "S", `<number:text>-</number:text>`+num(group)+maps("&gt;=0", "P")) +
		style("text", "A", `<number:text-content/>`+maps("&gt;0", "P", "&lt;0", "M", "=0", "Z"))
	if got := numberPattern(&el{name: "number"}); got != "General" {
		t.Errorf("no decimal places: %s", got)
	}
	for name, want := range map[string]string{
		"S": `#,##0;"-"#,##0`,
		"A": `#,##0;"-"#,##0;"-";@`,
	} {
		if got := codeOf(t, auto, name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestRangeList(t *testing.T) {
	got := rangeList("'Bảng điểm'.C6:'Bảng điểm'.G65 'It''s a'.A1")
	if want := []string{"'Bảng điểm'.C6:'Bảng điểm'.G65", "'It''s a'.A1"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
