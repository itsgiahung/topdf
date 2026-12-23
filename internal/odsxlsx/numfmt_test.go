package odsxlsx

import (
	"encoding/xml"
	"strings"
	"testing"
)

// numFmts reads the number format codes of a result.
func numFmts(t *testing.T, parts map[string]string) []string {
	t.Helper()
	var doc struct {
		NumFmts []struct {
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
	}
	if err := xml.Unmarshal([]byte(parts["xl/styles.xml"]), &doc); err != nil {
		t.Fatalf("styles.xml: %v", err)
	}
	var out []string
	for _, f := range doc.NumFmts {
		out = append(out, f.Code)
	}
	return out
}

// codeOf converts a workbook whose only cell uses a data style of the given
// name, and gives the format code that the result holds.
func codeOf(t *testing.T, data, dataName string) string {
	t.Helper()
	auto := data + `<style:style style:name="ce1" style:family="table-cell" style:data-style-name="` + dataName + `"/>`
	in := ods(t, auto, `<table:table table:name="S"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="float" office:value="1"><text:p>1</text:p></table:table-cell>
	</table:table-row></table:table>`)
	parts := convert(t, in)
	codes := numFmts(t, parts)
	if len(codes) != 1 {
		t.Fatalf("%s: got %d codes %q", dataName, len(codes), codes)
	}
	return codes[0]
}

func TestNumberFormats(t *testing.T) {
	for _, c := range []struct {
		name, data, want string
	}{
		{"grouped decimals", `<number:number-style style:name="D">
			<number:number number:decimal-places="2" number:min-decimal-places="2" number:min-integer-digits="1" number:grouping="true"/>
			</number:number-style>`, "#,##0.00"},
		{"plain decimals", `<number:number-style style:name="D"><number:number number:decimal-places="3"/></number:number-style>`, "0.000"},
		{"whole numbers", `<number:number-style style:name="D"><number:number number:decimal-places="0" number:min-integer-digits="3"/></number:number-style>`, "000"},
		{"scaling by a thousand", `<number:number-style style:name="D">
			<number:number number:decimal-places="0" number:min-integer-digits="1"/>
			<number:text>,</number:text></number:number-style>`, `0","`},
		{"percent", `<number:percentage-style style:name="D">
			<number:number number:decimal-places="1" number:min-decimal-places="1" number:min-integer-digits="1"/><number:text>%</number:text>
			</number:percentage-style>`, "0.0%"},
		{"currency in front", `<number:currency-style style:name="D">
			<number:currency-symbol>$</number:currency-symbol><number:number number:decimal-places="2" number:min-integer-digits="1" number:grouping="true"/>
			</number:currency-style>`, `"$"#,##0.00`},
		{"currency behind", `<number:currency-style style:name="D">
			<number:number number:decimal-places="0" number:min-integer-digits="1"/><number:text>-</number:text>
			<number:currency-symbol>€</number:currency-symbol></number:currency-style>`, `0"-""€"`},
		{"date", `<number:date-style style:name="D">
			<number:year number:style="long"/><number:text>-</number:text><number:month number:style="long"/>
			<number:text>-</number:text><number:day number:style="long"/></number:date-style>`, `yyyy"-"mm"-"dd`},
		{"date with a name", `<number:date-style style:name="D">
			<number:day/><number:text> </number:text><number:month number:textual="true" number:style="long"/>
			<number:text> </number:text><number:year/></number:date-style>`, `d" "mmmm" "yy`},
		{"time", `<number:time-style style:name="D">
			<number:hours number:style="long"/><number:text>:</number:text><number:minutes number:style="long"/></number:time-style>`, `hh":"mm`},
		{"time with seconds and am", `<number:time-style style:name="D">
			<number:hours/><number:text>:</number:text><number:minutes number:style="long"/><number:text>:</number:text>
			<number:seconds number:style="long"/><number:text> </number:text><number:am-pm/></number:time-style>`, `h":"mm":"ss" "AM/PM`},
		{"hours that pass a day", `<number:time-style style:name="D" number:truncate-on-overflow="false">
			<number:hours number:style="long"/><number:text>:</number:text><number:minutes number:style="long"/></number:time-style>`, `[hh]":"mm`},
		{"fraction", `<number:number-style style:name="D">
			<number:fraction number:min-integer-digits="1" number:min-numerator-digits="1" number:denominator-value="8"/>
			</number:number-style>`, "0 ?/8"},
		{"scientific", `<number:number-style style:name="D">
			<number:scientific-number number:decimal-places="2" number:min-integer-digits="1" number:min-exponent-digits="2" number:exponent-interval="1"/>
			</number:number-style>`, "0.00E+00"},
		{"engineering", `<number:number-style style:name="D">
			<number:scientific-number number:decimal-places="1" number:min-integer-digits="1" number:min-exponent-digits="1" number:exponent-interval="3"/>
			</number:number-style>`, "##0.0E+0"},
		{"with a colour and a fill", `<number:number-style style:name="D">
			<style:text-properties fo:color="#ff0000"/><number:number number:decimal-places="0"/>
			<number:fill-character>.</number:fill-character></number:number-style>`, `[Red]0*.`},
		{"text", `<number:text-style style:name="D"><number:text-content/></number:text-style>`, "@"},
		{"a section for each sign", `<number:number-style style:name="D">
			<number:number number:decimal-places="0" number:min-integer-digits="1"/>
			<style:map style:condition="value()&lt;0" style:apply-style-name="NEG"/></number:number-style>
			<number:number-style style:name="NEG"><number:text>(</number:text><number:number number:decimal-places="2"/><number:text>)</number:text></number:number-style>`, `[<0]"("0.00")";0`},
	} {
		if got := codeOf(t, c.data, "D"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBooleanHasNoFormat(t *testing.T) {
	in := ods(t, `<number:boolean-style style:name="B"><number:boolean/></number:boolean-style>
		<style:style style:name="ce1" style:family="table-cell" style:data-style-name="B"/>`,
		`<table:table table:name="S"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="boolean" office:boolean-value="true"><text:p>TRUE</text:p></table:table-cell>
		</table:table-row></table:table>`)
	parts := convert(t, in)
	if codes := numFmts(t, parts); len(codes) != 0 {
		t.Errorf("a boolean wants no format, got %q", codes)
	}
	if got := value(t, parts, "A1"); got != "1" {
		t.Errorf("the cell is %q, want 1", got)
	}
}

func TestDateFormatNeedsNoStyle(t *testing.T) {
	// a date without a data style still prints as a date, not as 45352
	in := ods(t, ``, `<table:table table:name="S"><table:table-row>
		<table:table-cell office:value-type="date" office:date-value="2024-03-01"><text:p>2024-03-01</text:p></table:table-cell>
		</table:table-row></table:table>`)
	parts := convert(t, in)
	if codes := numFmts(t, parts); len(codes) != 1 || !strings.Contains(codes[0], "yyyy") {
		t.Errorf("got %q, want a date code", codes)
	}
}

func TestDigitsAreBounded(t *testing.T) {
	code := codeOf(t, `<number:number-style style:name="D"><number:number number:decimal-places="1000000" number:min-integer-digits="1000000"/></number:number-style>`, "D")
	if len(code) > 100 {
		t.Errorf("a format of %d letters", len(code))
	}
}
