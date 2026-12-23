package msppt

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/itsgiahung/topdf/internal/odraw"
)

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // also replaces characters XML forbids
	return b.String()
}

// emu turns the units of drawings, 1/576 inch, into EMUs.
func emu(v int) int { return mul(float64(v) * 914400 / 576) }

// fieldValue is the text a date or a slide number field shows.
func fieldValue(field string, number int) string {
	if field == "slidenum" {
		return fmt.Sprint(number)
	}
	layouts := map[string]string{"datetime1": "02/01/2006", "datetime2": "Monday, January 02, 2006",
		"datetime3": "02 January 2006", "datetime4": "January 02, 2006", "datetime5": "02-Jan-06",
		"datetime6": "January 06", "datetime7": "Jan-06", "datetime8": "02/01/2006",
		"datetime9": "02/01/06", "datetime10": "15:04", "datetime11": "15:04:05",
		"datetime12": "03:04 PM", "datetime13": "03:04:05 PM"}
	layout, ok := layouts[field]
	if !ok {
		layout = "02/01/2006"
	}
	return time.Now().Format(layout)
}

// fillXML paints the inside of a shape.
func fillXML(fill, pattern, back string) string {
	if fill != "" && pattern != "" && back != "" {
		return `<a:pattFill prst="` + pattern + `"><a:fgClr><a:srgbClr val="` + fill +
			`"/></a:fgClr><a:bgClr><a:srgbClr val="` + back + `"/></a:bgClr></a:pattFill>`
	}
	if fill != "" {
		return `<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill>`
	}
	return "<a:noFill/>"
}

// paintXML is the paint a shape has of its own, or its flat fill.
func paintXML(paint, fill, pattern, back string) string {
	if paint != "" {
		return paint
	}
	return fillXML(fill, pattern, back)
}

// lineXML outlines a shape.
func lineXML(color, dash string, width num, head, tail *[3]string, pattern, back string) string {
	attr := ""
	if width.ok {
		attr = fmt.Sprintf(` w="%d"`, width.v)
	}
	if color == "" {
		return "<a:ln" + attr + "><a:noFill/></a:ln>"
	}
	var ends strings.Builder
	for _, one := range []struct {
		tag   string
		arrow *[3]string
	}{{"headEnd", head}, {"tailEnd", tail}} {
		if one.arrow == nil {
			continue
		}
		attributes := ` type="` + one.arrow[0] + `"`
		if one.arrow[1] != "" {
			attributes += ` w="` + one.arrow[1] + `"`
		}
		if one.arrow[2] != "" {
			attributes += ` len="` + one.arrow[2] + `"`
		}
		ends.WriteString("<a:" + one.tag + attributes + "/>")
	}
	dashXML := ""
	if dash != "" {
		dashXML = `<a:prstDash val="` + dash + `"/>`
	}
	return "<a:ln" + attr + ">" + fillXML(color, pattern, back) + dashXML + ends.String() + "</a:ln>"
}

// geomXML writes the outline of a shape: a known one, or a path of its own.
func geomXML(preset string, p *odraw.Path, adjust []int, fill string) string {
	if p == nil {
		var guides strings.Builder
		for i, value := range adjust {
			fmt.Fprintf(&guides, `<a:gd name="adj%d" fmla="val %d"/>`, i+1, value)
		}
		return `<a:prstGeom prst="` + preset + `"><a:avLst>` + guides.String() + `</a:avLst></a:prstGeom>`
	}
	return p.XML(fill != "")
}

// xfrmAttributes turns a rotation and two flips into attributes.
func xfrmAttributes(rotation int, flipH, flipV bool) string {
	var parts []string
	if rotation != 0 {
		parts = append(parts, fmt.Sprintf(`rot="%d"`, rotation))
	}
	if flipH {
		parts = append(parts, `flipH="1"`)
	}
	if flipV {
		parts = append(parts, `flipV="1"`)
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

// xfrmBox swaps the sides of a shape that is turned a quarter round, so that a
// reader turning it again lands on the same place.
func xfrmBox(b box, rotation int) box {
	// From 45 to 135 degrees, and from 225 to 315, the file keeps the box as it
	// looks, not as it was before the turn.
	if turn := (rotation%10800000 + 10800000) % 10800000; turn >= 2700000 && turn < 8100000 {
		return box{mul(float64(b.left) + float64(b.width-b.height)/2), mul(float64(b.top) + float64(b.height-b.width)/2),
			b.height, b.width}
	}
	return b
}

// runXML writes the looks of a run of text.
func runXML(r run) string {
	attrs := []string{`lang="en-US"`}
	switch r.bold {
	case on:
		attrs = append(attrs, `b="1"`)
	case off:
		attrs = append(attrs, `b="0"`)
	}
	switch r.italic {
	case on:
		attrs = append(attrs, `i="1"`)
	case off:
		attrs = append(attrs, `i="0"`)
	}
	switch r.underline {
	case on:
		attrs = append(attrs, `u="sng"`)
	case off:
		attrs = append(attrs, `u="none"`)
	}
	if r.size > 0 {
		attrs = append(attrs, fmt.Sprintf(`sz="%d"`, r.size*100))
	}
	if r.raise != 0 {
		attrs = append(attrs, fmt.Sprintf(`baseline="%d"`, r.raise*1000))
	}
	color := ""
	if r.color != "" {
		color = `<a:solidFill><a:srgbClr val="` + r.color + `"/></a:solidFill>`
	}
	face := ""
	if r.face != "" {
		face = `<a:latin typeface="` + escape(r.face) + `"/><a:ea typeface="` + escape(r.face) + `"/>`
	}
	return "<a:rPr " + strings.Join(attrs, " ") + ">" + color + face + "</a:rPr>"
}

// fieldLook marks the words of a field as British, whose dates read as
// fieldValue writes them; pptxdocx keeps the words of a language it does not know.
func fieldLook(look string) string {
	return strings.Replace(look, `lang="en-US"`, `lang="en-GB"`, 1)
}

// paragraphs writes the text of one shape, paragraph by paragraph.
func paragraphs(b textBox, fieldID, number int) string {
	c := b.content
	source := c.runs
	if len(source) == 0 {
		source = []run{{text: c.text}}
	}
	if b.field != "" {
		first := source[0]
		first.text = fieldValue(b.field, number)
		source = []run{first}
	}
	pieces := [][]run{nil}
	for _, one := range source {
		text := strings.ReplaceAll(one.text, "\v", "\n")
		start := 0
		for at, ch := range text {
			if ch != '\r' && ch != '\n' {
				continue
			}
			if at > start {
				one.text = text[start:at]
				pieces[len(pieces)-1] = append(pieces[len(pieces)-1], one)
			}
			pieces = append(pieces, nil)
			start = at + 1
		}
		if start < len(text) {
			one.text = text[start:]
			pieces[len(pieces)-1] = append(pieces[len(pieces)-1], one)
		}
	}
	var out strings.Builder
	for index, fragments := range pieces {
		alignment, level, bullet := stringAt(c.aligns, index), intAt(c.levels, index), boolAt(c.bullets, index)
		// A leading tab is how older text keeps itself in line; the margin of a
		// paragraph says the same to a reader that measures tabs differently.
		tabs := 0
		for i := range fragments {
			count := len(fragments[i].text) - len(strings.TrimLeft(fragments[i].text, "\t"))
			tabs += count
			fragments[i].text = fragments[i].text[count:]
			if fragments[i].text != "" {
				break
			}
		}
		attributes := ""
		if alignment != "" {
			attributes += ` algn="` + alignment + `"`
		}
		if level != 0 {
			attributes += fmt.Sprintf(` lvl="%d"`, level)
		}
		if c.tabSize.ok && c.tabSize.v > 0 {
			attributes += fmt.Sprintf(` defTabSz="%d"`, emu(c.tabSize.v))
		}
		left, indent := numAt(c.lefts, index), numAt(c.indents, index)
		if tabs > 0 && alignment != "ctr" && len(c.tabs) > 0 && (!left.ok || left.v == 0) {
			left = some(c.tabs[min(tabs-1, len(c.tabs)-1)].pos)
			indent = left
		}
		// A hanging bullet is how PowerPoint shows a paragraph whose margins are
		// both zero; DrawingML would put the bullet on top of the text.
		if bullet && (!left.ok || left.v == 0) && (!indent.ok || indent.v == 0) {
			left, indent = some(216), some(0)
		}
		if left.ok {
			attributes += fmt.Sprintf(` marL="%d"`, emu(left.v))
			attributes += fmt.Sprintf(` indent="%d"`, emu(indent.get(0)-left.v))
		} else if indent.ok {
			attributes += fmt.Sprintf(` indent="%d"`, emu(indent.v))
		}
		var marks strings.Builder
		if bullet {
			if !left.ok && !indent.ok && b.placeholder {
				room := 216
				if level != 0 {
					room = 180
				}
				attributes += fmt.Sprintf(` marL="%d" indent="-%d"`, emu(216+level*252), emu(room))
			}
			if color := stringAt(c.colors, index); color != "" {
				marks.WriteString(`<a:buClr><a:srgbClr val="` + color + `"/></a:buClr>`)
			}
			if size := numAt(c.sizes, index); size.ok {
				if size.v > 0 {
					fmt.Fprintf(&marks, `<a:buSzPct val="%d"/>`, size.v*1000)
				} else if size.v < 0 {
					fmt.Fprintf(&marks, `<a:buSzPts val="%d"/>`, -size.v*100)
				}
			}
			if face := stringAt(c.faces, index); face != "" {
				marks.WriteString(`<a:buFont typeface="` + escape(face) + `"/>`)
			}
			char := stringAt(c.chars, index)
			if char == "" {
				char = "•"
			}
			// Wingdings marks are kept in the private area; readers know them
			// by the code of the font.
			if r := []rune(char); strings.EqualFold(stringAt(c.faces, index), "wingdings") && r[0] >= 0xF000 && r[0] <= 0xF0FF {
				char = string(r[0] - 0xF000)
			}
			number := ""
			if at := intAt(c.pp9, index); at < len(c.numbers) {
				number = c.numbers[at]
			}
			if number != "" {
				marks.WriteString(`<a:buAutoNum ` + number + `/>`)
			} else {
				marks.WriteString(`<a:buChar char="` + escape(char) + `"/>`)
			}
		} else {
			marks.WriteString("<a:buNone/>")
		}
		var stops strings.Builder
		if len(c.tabs) > 0 {
			stops.WriteString("<a:tabLst>")
			for _, t := range c.tabs {
				if t.pos >= 0 {
					fmt.Fprintf(&stops, `<a:tab pos="%d" algn="%s"/>`, emu(t.pos), t.align)
				}
			}
			stops.WriteString("</a:tabLst>")
		}
		var spacing strings.Builder
		for _, one := range []struct {
			tag    string
			values []num
		}{{"lnSpc", c.lines}, {"spcBef", c.befores}, {"spcAft", c.afters}} {
			if v := numAt(one.values, index); v.ok {
				if v.v >= 0 {
					fmt.Fprintf(&spacing, `<a:%s><a:spcPct val="%d"/></a:%s>`, one.tag, v.v*1000, one.tag)
				} else {
					fmt.Fprintf(&spacing, `<a:%s><a:spcPts val="%d"/></a:%s>`, one.tag, mul(float64(-v.v)*12.5), one.tag)
				}
			}
		}
		out.WriteString("<a:p><a:pPr" + attributes + ">" + spacing.String() + marks.String() + stops.String() + "</a:pPr>")
		for _, fragment := range fragments {
			look := runXML(fragment)
			target := "<a:r>" + look + `<a:t xml:space="preserve">` + escape(fragment.text) + "</a:t></a:r>"
			if b.field != "" {
				target = fmt.Sprintf(`<a:fld id="{00000000-0000-0000-0000-%012d}" type="%s">`, fieldID, b.field) +
					fieldLook(look) + "<a:t>" + escape(fragment.text) + "</a:t></a:fld>"
			}
			out.WriteString(target)
		}
		out.WriteString("</a:p>")
	}
	return out.String()
}

func stringAt(window []string, i int) string {
	if i < len(window) {
		return window[i]
	}
	return ""
}

func boolAt(window []bool, i int) bool { return i < len(window) && window[i] }

func intAt(window []int, i int) int {
	if i < len(window) {
		return window[i]
	}
	return 0
}

func numAt(window []num, i int) num {
	if i < len(window) {
		return window[i]
	}
	return num{}
}
