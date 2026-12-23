package xlsxdocx

import (
	"strconv"
	"strings"
)

// diagonal draws the lines across a cell of a format.
func (p *page) diagonal(over *strings.Builder, style int, at box) {
	d := p.s.b.st.diagonalAt(style)
	if d.style == "" || p.s.b.full() {
		return
	}
	width := float64(lines[d.style].size) / 8 * p.scale
	line := `<a:ln w="` + strconv.FormatInt(emu(width), 10) + `">` + solid(or(d.color, "000000")) + `</a:ln>`
	for _, one := range []struct {
		drawn bool
		flip  string
	}{{d.down, ""}, {d.up, ` flipV="1"`}} {
		if one.drawn {
			over.WriteString(p.preset(at, 0, false, "line", one.flip, `<a:noFill/>`, line, ""))
		}
	}
}

func solid(color string) string {
	return `<a:solidFill><a:srgbClr val="` + color + `"/></a:solidFill>`
}

const (
	red    = "E0483E"
	yellow = "F2B33D"
	green  = "4EA85B"
	gray   = "808080"
	pale   = "D0D0D0"
)

// icon draws the icon of a conditional format at the left of a cell, as a
// simple shape of its colour.
func (p *page) icon(over *strings.Builder, l look, cell box) {
	if p.s.b.full() {
		return
	}
	size := min(9*p.scale, cell.h-1, cell.w-2)
	if size <= 1 {
		return
	}
	at := box{cell.x + 1.5, cell.y + cell.h - size - (cell.h-size)/4, size, size}
	i, n := l.iconAt, l.iconsIn
	draw := func(geom string, turn float64, color string, at box) {
		over.WriteString(p.preset(at, turn, false, geom, "", solid(color), "<a:ln><a:noFill/></a:ln>", ""))
	}
	// the colours from the lowest icon to the highest one
	colors := map[int][]string{3: {red, yellow, green}, 4: {red, yellow, yellow, green}, 5: {red, yellow, yellow, yellow, green}}[n]
	switch name := l.icons; {
	case strings.Contains(name, "Arrows"):
		turns := map[int][]float64{3: {-90, 0, 90}, 4: {-90, -45, 45, 90}, 5: {-90, -45, 0, 45, 90}}[n]
		color := colors[i]
		if strings.HasSuffix(name, "Gray") {
			color = gray
		}
		draw("rightArrow", turns[i], color, at)
	case strings.Contains(name, "Flags"):
		draw("rect", 0, "404040", box{at.x, at.y, size / 8, size})
		draw("triangle", -90, colors[i], box{at.x + size/4, at.y, size * .6, size * .7})
	case strings.Contains(name, "Signs"):
		draw([3]string{"diamond", "triangle", "ellipse"}[min(i, 2)], 0, colors[i], at)
	case strings.Contains(name, "Symbols"):
		draw("ellipse", 0, colors[i], at)
		mark := plain([3]string{"×", "!", "✓"}[min(i, 2)])
		f := font{name: "Arial", size: size / p.scale * .9, bold: true, color: "FFFFFF"}
		over.WriteString(p.shape(box{at.x, at.y, size, size * 1.1}, 0, false, `<a:noFill/>`,
			paragraph(p.s.b.fonts.layOut(mark, f, 0, false), f, p.scale, "center", 0)))
	case strings.Contains(name, "Rating"), strings.Contains(name, "Quarters"): // bars that fill up
		filled := i + 5 - n // of four: 4Rating has no empty one
		for k := range 4 {
			color := pale
			if k < filled {
				color = "44546A"
			}
			h := size * float64(k+1) / 4
			draw("rect", 0, color, box{at.x + float64(k)*size/4, at.y + size - h, size / 5, h})
		}
	case name == "4RedToBlack":
		draw("ellipse", 0, [4]string{"404040", gray, "F4A09A", red}[min(i, 3)], at)
	default: // the traffic lights
		if n == 4 {
			colors = []string{"262626", red, yellow, green}
		}
		draw("ellipse", 0, colors[i], at)
	}
}
