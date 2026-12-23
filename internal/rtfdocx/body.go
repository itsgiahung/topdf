package rtfdocx

import (
	"strings"
)

// writeBlocks writes paragraphs and tables in order.
func (c *conv) writeBlocks(b *strings.Builder, blocks []any) {
	for _, bl := range blocks {
		if b.Len() > maxText {
			*c.wrote = maxText + 1
			return
		}
		switch x := bl.(type) {
		case *paraBlock:
			c.writePara(b, x)
		case *table:
			c.writeTable(b, x)
		}
	}
}

func (c *conv) writePara(b *strings.Builder, p *paraBlock) {
	pr := c.pPr(p.pap, c.rPr(p.mark))
	if p.sect != "" {
		pr = pr[:len(pr)-len("</w:pPr>")] + p.sect + "</w:pPr>"
	}
	b.WriteString("<w:p>")
	b.WriteString(pr)
	for _, s := range p.parts {
		b.WriteString(s)
	}
	b.WriteString("</w:p>")
}
