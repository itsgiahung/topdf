package xlsxdocx

import (
	"fmt"
	"strings"
	"testing"
)

// Cells without a stored result are worked out.
func TestFormulas(t *testing.T) {
	cases := [][2]string{
		{`SUM(A1:A4)`, "10"}, {`SUM($A$1:A2,5)`, "8"}, {`MIN(A1:A4)`, "1"}, {`MAX(A1:A4,9)`, "9"},
		{`AVERAGE(A1:A4)`, "2.5"}, {`COUNT(A1:B4)`, "4"}, {`COUNTA(A1:B4)`, "8"}, {`PRODUCT(A1:A4)`, "24"},
		{`COUNTIF(A1:A4,"&gt;=2")`, "3"}, {`COUNTIF(A1:A4,"&lt;&gt;2")`, "3"}, {`COUNTIF(A1:A4,3)`, "1"}, {`COUNTIF(B1:B4,"yes")`, "1"},
		{`SUBTOTAL(9,A1:A4)`, "10"}, {`SUBTOTAL(101,A1:A4)`, "2.5"}, {`SUM(C1:C9)`, "0"}, {`MAX(C1:C9)`, "0"},
		{`IF(A1&gt;0,"yes","no")`, "yes"}, {`IF(A1&lt;0,1)`, "FALSE"}, {`IF(1/0,1,2)`, "#VALUE!"}, {`IFERROR(1/0,7)`, "7"}, {`IFERROR(8,7)`, "8"},
		{`AND(TRUE,A1=1,A2&lt;=2)`, "TRUE"}, {`AND(1,0)`, "FALSE"}, {`OR(FALSE,0)`, "FALSE"}, {`OR(0,A1)`, "TRUE"}, {`NOT(A1)`, "FALSE"},
		{`ISERROR(1/0)`, "TRUE"}, {`ISNUMBER(A1)`, "TRUE"}, {`ISTEXT(B1)`, "TRUE"}, {`ISBLANK(C1)`, "TRUE"},
		{`LEN("Hà Nội")`, "6"}, {`TRIM("  a   b ")`, "a b"}, {`UPPER("abc")`, "ABC"}, {`LOWER("ABC")`, "abc"},
		{`LEFT("abc")`, "a"}, {`LEFT("abc",2)`, "ab"}, {`RIGHT("abc",2)`, "bc"}, {`RIGHT("abc",9)`, "abc"},
		{`SEARCH("B","abc")`, "2"}, {`FIND("c","abc")`, "3"}, {`FIND("C","abc")`, "#VALUE!"}, {`EXACT("a","A")`, "FALSE"},
		{`ABS(-4)`, "4"}, {`INT(3.9)`, "3"}, {`MOD(7,3)`, "1"}, {`MOD(7,0)`, "#VALUE!"}, {`WEEKDAY(1)`, "1"}, {`WEEKDAY(2,2)`, "1"},
		{`TODAY()&gt;45000`, "TRUE"}, {`NOW()&gt;=TODAY()`, "TRUE"}, {`ROW()-ROW()`, "0"}, {`COLUMN()`, "4"},
		{`-A2+3^2*2`, "16"}, {`+50%`, "0.5"}, {`(1+2)*3`, "9"}, {`"say ""hi"""`, `say "hi"`}, {`_xlfn.ABS(1)`, "1"},
		{`B1&lt;&gt;"x"`, "TRUE"}, {`B1&gt;A1`, "TRUE"}, {`TRUE&gt;B1`, "TRUE"}, {`C1=0`, "TRUE"},
		// Each of these cannot be worked out, so the cell stays empty.
		{`NOSUCH(1)`, ""}, {`SUM(1`, ""}, {`(1`, ""}, {`"open`, ""}, {`1+`, ""}, {`ROW(A1)`, ""}, {`ABS()`, ""},
		{`SUBTOTAL(7,A1)`, ""}, {`COUNTIF(1,2)`, ""}, {`Sheet2!A1`, ""}, {`ABS(1 2)`, ""},
	}
	var rows strings.Builder
	rows.WriteString(`<sheetData>`)
	for i, c := range cases {
		n := i + 1
		rows.WriteString(fmt.Sprintf(`<row r="%d">`, n))
		if n <= 4 {
			rows.WriteString(fmt.Sprintf(`<c r="A%d"><v>%d</v></c>`, n, n) + str(fmt.Sprintf("B%d", n), []string{"yes", "no", "maybe", "x"}[i]))
		}
		rows.WriteString(fmt.Sprintf(`<c r="D%d" t="str"><f>%s</f></c>`, n, c[0]) + str(fmt.Sprintf("E%d", n), fmt.Sprintf("end%d.", n)) + `</row>`)
	}
	rows.WriteString(`</sheetData>`)
	body := plainText(one(t, rows.String(), nil))
	for i, c := range cases {
		// The result stands right before the mark of its row.
		end := fmt.Sprintf("end%d.", i+1)
		at := strings.Index(body, end)
		if at < 0 {
			t.Fatalf("no %s", end)
		}
		got := body[:at]
		if i > 0 {
			got = got[strings.LastIndex(got, fmt.Sprintf("end%d.", i))+len(fmt.Sprintf("end%d.", i)):]
		}
		got = strings.TrimSpace(got)
		if i < 4 {
			got = strings.TrimPrefix(got, fmt.Sprintf("%d%s", i+1, []string{"yes", "no", "maybe", "x"}[i]))
		}
		if got = strings.TrimSpace(got); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

// plainText drops the tags of a document.
func plainText(xml string) string {
	var out strings.Builder
	inside := false
	for _, r := range xml {
		switch {
		case r == '<':
			inside = true
		case r == '>':
			inside = false
		case !inside:
			out.WriteRune(r)
		}
	}
	return strings.ReplaceAll(out.String(), "&quot;", `"`)
}

// Every kind of rule colours the cells that it holds for.
func TestConditionalFormats(t *testing.T) {
	// Each rule has a column of the numbers 1 to 5 and a colour of its own.
	rules := []struct {
		attrs, inner string
		cells        int
	}{
		{`type="cellIs" operator="greaterThan"`, `<formula>3</formula>`, 2},
		{`type="cellIs" operator="lessThanOrEqual"`, `<formula>2</formula>`, 2},
		{`type="cellIs" operator="between"`, `<formula>4</formula><formula>2</formula>`, 3},
		{`type="cellIs" operator="notBetween"`, `<formula>2</formula><formula>4</formula>`, 2},
		{`type="cellIs" operator="notEqual"`, `<formula>1</formula>`, 4},
		{`type="top10" rank="2"`, ``, 2},
		{`type="top10" rank="40" percent="1" bottom="1"`, ``, 2},
		{`type="aboveAverage"`, ``, 2},
		{`type="aboveAverage" aboveAverage="0" equalAverage="1"`, ``, 3},
		{`type="aboveAverage" stdDev="1"`, ``, 1},
		{`type="duplicateValues"`, ``, 0},
		{`type="uniqueValues"`, ``, 5},
		{`type="containsText" text="3"`, ``, 1},
		{`type="notContainsText" text="3"`, ``, 4},
		{`type="beginsWith" text="4"`, ``, 1},
		{`type="endsWith" text="5"`, ``, 1},
		{`type="expression" stopIfTrue="1"`, `<formula>MOD(ROW(),2)=0</formula>`, 2},
		{`type="timePeriod"`, ``, 0},
		{`type="cellIs" operator="odd"`, `<formula>1</formula>`, 0},
		{`type="containsText"`, ``, 0},
	}
	var rows, conds, dxfs strings.Builder
	rows.WriteString(`<sheetData>`)
	for n := 1; n <= 5; n++ {
		rows.WriteString(fmt.Sprintf(`<row r="%d">`, n))
		for i := range len(rules) + 3 {
			rows.WriteString(fmt.Sprintf(`<c r="%c%d"><v>%d</v></c>`, 'A'+i, n, n))
		}
		rows.WriteString(`</row>`)
	}
	rows.WriteString(`</sheetData>`)
	for i, r := range rules {
		conds.WriteString(fmt.Sprintf(`<conditionalFormatting sqref="%c1:%c5"><cfRule %s dxfId="%d" priority="%d">%s</cfRule></conditionalFormatting>`, 'A'+i, 'A'+i, r.attrs, i, i+1, r.inner))
		dxfs.WriteString(fmt.Sprintf(`<dxf><font><b/><i/><strike/><u/></font><fill><patternFill><bgColor rgb="FFAA%04d"/></patternFill></fill><border><left style="thin"/></border></dxf>`, i))
	}
	n := len(rules)
	for i, inner := range []string{
		`type="colorScale"><colorScale><cfvo type="min"/><cfvo type="percentile" val="50"/><cfvo type="max"/><color rgb="FFBB0001"/><color rgb="FFBB0002"/><color rgb="FFBB0003"/></colorScale`,
		`type="dataBar"><dataBar><cfvo type="num" val="0"/><cfvo type="percent" val="100"/><color rgb="FFCC0001"/></dataBar`,
		`type="iconSet"><iconSet iconSet="3Arrows" reverse="1" showValue="0"><cfvo type="percent" val="0"/><cfvo type="formula" val="2"/><cfvo type="num" val="4" gte="0"/></iconSet`,
	} {
		conds.WriteString(fmt.Sprintf(`<conditionalFormatting sqref="%c1:%c5"><cfRule priority="99" %s></cfRule></conditionalFormatting>`, 'A'+n+i, 'A'+n+i, inner))
	}
	body := one(t, rows.String()+conds.String(), parts{"xl/styles.xml": `<styleSheet><cellXfs><xf/></cellXfs><dxfs>` + dxfs.String() + `</dxfs></styleSheet>`})
	for i, r := range rules {
		if got := strings.Count(body, fmt.Sprintf(`w:fill="AA%04d"`, i)); got != r.cells {
			t.Errorf("%s: %d cells coloured, want %d", r.attrs, got, r.cells)
		}
	}
	check(t, "scale and bar", body, `w:fill="BB0001"`, `w:fill="BB0002"`, `w:fill="BB0003"`, "CC0001")
}

// Every family of table style that comes with Excel gives cells a look.
func TestTableStyles(t *testing.T) {
	sheet := `<sheetData>`
	for n := 1; n <= 5; n++ {
		sheet += fmt.Sprintf(`<row r="%d">`, n) + str(fmt.Sprintf("A%d", n), "a") + str(fmt.Sprintf("B%d", n), "b") + str(fmt.Sprintf("C%d", n), "c") + `</row>`
	}
	sheet += `</sheetData><tableParts><tablePart r:id="t1"/></tableParts>`
	plain := one(t, sheet, nil)
	for _, name := range []string{"Light1", "Light8", "Light15", "Medium1", "Medium8", "Medium15", "Medium22", "Dark1", "Dark4", "Dark9"} {
		body := one(t, sheet, parts{
			"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="t1" Type="x/table" Target="../tables/t1.xml"/></Relationships>`,
			"xl/tables/t1.xml":                `<table ref="A1:C5" totalsRowCount="1"><tableStyleInfo name="TableStyle` + name + `" showRowStripes="1" showColumnStripes="1" showFirstColumn="1" showLastColumn="1"/></table>`,
		})
		if body == plain {
			t.Errorf("%s changes nothing", name)
		}
	}
}

// The codes of a header give the page, the sheet and the looks of the words.
func TestHeaderCodes(t *testing.T) {
	code := `&amp;L&amp;B&amp;I&amp;S&amp;U&amp;Xbold&amp;Y&amp;E low&amp;C&amp;"Arial,Bold Italic"&amp;14&amp;KFF0000Page &amp;P of &amp;N &amp;A&amp;R&amp;D &amp;T &amp;F&amp;&amp; &amp;"-,Regular"end`
	body := plainText(one(t, `<sheetData><row r="1">`+str("A1", "x")+`</row></sheetData><headerFooter differentOddEven="1" differentFirst="1" scaleWithDoc="0">
<oddHeader>`+code+`</oddHeader><oddFooter>&amp;Cfoot</oddFooter><firstHeader>`+code+`</firstHeader></headerFooter>`, nil))
	for _, want := range []string{"bold", "low", "Page 1 of 1 S", "&amp; end"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %q", want, body)
		}
	}
}
