package rtfdocx

import (
	"fmt"
	"strings"
)

// maxFonts and maxColors bound what a file may declare.
const (
	maxFonts  = 4096
	maxColors = 4096
)

// fontTable reads {\fonttbl{\f0\froman\fprq2\fcharset0 Times New Roman;}...}.
func (c *conv) fontTable(lo, hi int) {
	c.fonts = nil
	var name strings.Builder
	charset, idx, family := 0, 0, ""
	flush := func() {
		n := strings.TrimSpace(strings.TrimSuffix(name.String(), ";"))
		name.Reset()
		if n == "" || idx < 0 || idx >= maxFonts {
			charset = 0
			return
		}
		for len(c.fonts) <= idx {
			c.fonts = append(c.fonts, font{})
		}
		c.fonts[idx] = font{name: n, charset: charset}
		c.doc.Font(n, family)
		charset, family = 0, ""
	}
	for i := lo; i < hi; i++ {
		t := c.d.tk[i]
		switch t.kind {
		case tGroupOpen:
			// The name sits inside the font's own group, so look in; a private
			// note such as {\*\falt Times} is another name and is dropped.
			if k := i + 1; k < c.d.match[i] && c.d.tk[k].kind == tSymbol && c.d.tk[k].name == "*" {
				i = c.d.match[i]
			}
		case tWord:
			switch t.name {
			case "f":
				idx = t.n
			case "froman", "fswiss", "fmodern":
				family = t.name[1:]
			case "fcharset":
				charset = t.n
			}
		case tSymbol:
			if t.name == ";" {
				flush()
			}
		case tText:
			s := string(t.text)
			for {
				k := strings.IndexByte(s, ';')
				if k < 0 {
					name.WriteString(s)
					break
				}
				name.WriteString(s[:k])
				flush()
				s = s[k+1:]
			}
		}
	}
	flush()
}

// colorTable reads {\colortbl;\red0\green0\blue0;...}. Entry 0 is automatic.
func (c *conv) colorTable(lo, hi int) {
	c.colors = []string{""}
	var r, g, b int
	seen, first := false, true
	for i := lo; i < hi; i++ {
		t := c.d.tk[i]
		switch t.kind {
		case tGroupOpen:
			i = c.d.match[i]
		case tWord:
			switch t.name {
			case "red":
				r, seen = max(0, min(255, t.n)), true
			case "green":
				g, seen = max(0, min(255, t.n)), true
			case "blue":
				b, seen = max(0, min(255, t.n)), true
			}
		case tText:
			for _, ch := range t.text {
				if ch != ';' {
					continue
				}
				// The first entry is the automatic colour, mostly written empty.
				if first {
					first = false
					if seen {
						c.colors[0] = fmt.Sprintf("%02X%02X%02X", r, g, b)
					}
					r, g, b, seen = 0, 0, 0, false
					continue
				}
				if len(c.colors) < maxColors {
					c.colors = append(c.colors, fmt.Sprintf("%02X%02X%02X", r, g, b))
				}
				r, g, b, seen = 0, 0, 0, false
			}
		}
	}
}

// style is what a \s or \cs in the style sheet stands for.
type style struct {
	chp chp
	pap pap
	cs  bool
}

// styleSheet reads the styles. The text of a document usually repeats every
// property, so a style only fills what the text leaves out.
func (c *conv) styleSheet(lo, hi int) {
	c.styles = map[int]style{}
	c.cstyles = map[int]chp{}
	for i := lo; i < hi; i++ {
		t := c.d.tk[i]
		if t.kind != tGroupOpen {
			continue
		}
		c.readStyle(i+1, c.d.match[i])
		i = c.d.match[i]
	}
	for k, s := range c.styles {
		if s.cs {
			c.cstyles[k] = s.chp
		}
	}
}

func (c *conv) readStyle(lo, hi int) {
	saved := c.st
	c.st = newState()
	id, char := 0, false
	found := false
	for i := lo; i < hi; i++ {
		t := c.d.tk[i]
		switch t.kind {
		case tGroupOpen:
			i = c.d.match[i]
		case tWord:
			switch t.name {
			case "s":
				id, found = t.n, true
			case "cs":
				id, found, char = t.n, true, true
			default:
				c.prop(t)
			}
		}
	}
	if found && id >= 0 && id < 4096 {
		c.styles[id] = style{chp: c.st.chp, pap: c.st.pap, cs: char}
	}
	c.st = saved
}
