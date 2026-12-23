package xlsxdocx

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// headFoot writes the header and the footer of a page over it.
func (p *page) headFoot(out *strings.Builder, total int) {
	s := p.s
	kind := 0
	if s.firstHF && p.first {
		kind = 2
	} else if s.evenHF && p.number%2 == 0 {
		kind = 1
	}
	w, h := s.size()
	scale := p.scale
	if s.fixedHF {
		scale = 1
	}
	for end, code := range s.hf[kind] {
		if strings.Contains(code, "&G") {
			p.headPics(out, end, [3]string{"", "EVEN", "FIRST"}[kind])
		}
		for i, runs := range p.codes(code, total) {
			lines := s.b.fonts.layOut(runs, s.b.st.fontAt(0), w/scale, true)
			if textOf(runs) == "" {
				continue
			}
			c := content{lines: lines, font: s.b.st.fontAt(0), h: [3]string{"left", "center", "right"}[i], v: "top"}
			at := box{s.margin[0] - p.left, s.margin[4] - p.top, w - s.margin[0] - s.margin[1], heightOf(lines) * scale}
			if end == 1 {
				at.y = h - s.margin[5] - at.h - p.top
			}
			sized := *p
			sized.scale = scale
			c.over(out, &sized, at, at)
		}
	}
}

// headPic is a picture of a header or footer, with its size in points.
type headPic struct {
	part string
	w, h float64
}

// readHeadPics reads the old drawing that holds the pictures of &G.
func (s *sheet) readHeadPics(part string) error {
	if part == "" {
		return nil
	}
	root, err := s.b.f.XML(part)
	if err != nil {
		return nil // VML need not be XML; the page prints without the picture
	}
	rels, err := s.b.f.Rels(part)
	if err != nil {
		return err
	}
	for _, n := range root.All("shape") {
		var at headPic
		for _, one := range strings.Split(n.Attr("style"), ";") {
			name, v, _ := strings.Cut(one, ":")
			x, ok := parseNum(strings.TrimSuffix(strings.TrimSpace(v), "pt"))
			switch {
			case !ok || x <= 0 || x > 2000:
			case strings.TrimSpace(name) == "width":
				at.w = x
			case strings.TrimSpace(name) == "height":
				at.h = x
			}
		}
		at.part = rels[n.Kid("imagedata").RID("relid")].Target
		if at.part != "" && at.w > 0 && at.h > 0 && len(s.headPics) < 18 {
			if s.headPics == nil {
				s.headPics = map[string]headPic{}
			}
			s.headPics[strings.ToUpper(n.Attr("id"))] = at
		}
	}
	return nil
}

// headPics draws the pictures of a header (end 0) or footer behind the cells.
func (p *page) headPics(out *strings.Builder, end int, kind string) {
	s := p.s
	w, h := s.size()
	for i, side := range [3]string{"L", "C", "R"} {
		pic, ok := s.headPics[side+"HF"[end:end+1]+kind]
		if !ok || s.b.full() {
			continue
		}
		data, err := s.b.f.Part(pic.part)
		if err != nil || data == nil {
			continue
		}
		id := s.b.doc.Picture(pic.part, data)
		if id == "" {
			continue
		}
		x := [3]float64{s.margin[0], (s.margin[0] + w - s.margin[1] - pic.w) / 2, w - s.margin[1] - pic.w}[i]
		y := s.margin[4]
		if end == 1 {
			y = h - s.margin[5] - pic.h
		}
		out.WriteString(p.preset(box{x - p.left, y - p.top, pic.w, pic.h}, 0, true, "rect", "",
			`<a:blipFill><a:blip r:embed="`+id+`"/><a:stretch><a:fillRect/></a:stretch></a:blipFill>`, `<a:ln><a:noFill/></a:ln>`, ""))
	}
}

// codes reads the left, middle and right part of a header such as
// "&L&BReport&RPage &P of &N".
func (p *page) codes(code string, total int) (out [3][]run) {
	usual := p.s.b.st.fontAt(0)
	at, f := 1, usual
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			own := f
			out[at] = append(out[at], run{text.String(), &own})
			text.Reset()
		}
	}
	for i := 0; i < len(code); i++ {
		if code[i] != '&' || i+1 == len(code) {
			text.WriteByte(code[i])
			continue
		}
		i++
		switch c := code[i]; c {
		case 'L', 'C', 'R':
			flush()
			at, f = strings.IndexByte("LCR", c), usual
		case 'P':
			text.WriteString(strconv.Itoa(p.number))
		case 'N':
			text.WriteString(strconv.Itoa(total))
		case 'A':
			text.WriteString(p.s.name)
		case 'D':
			text.WriteString(time.Now().Format("02/01/2006"))
		case 'T':
			text.WriteString(time.Now().Format("15:04"))
		case 'F', 'Z', 'G': // the name of the file and pictures are not known here
		case 'B', 'I', 'S', 'U', 'E', 'X', 'Y':
			flush()
			switch c {
			case 'B':
				f.bold = !f.bold
			case 'I':
				f.italic = !f.italic
			case 'S':
				f.strike = !f.strike
			case 'U', 'E':
				f.underline = toggle(f.underline, map[byte]string{'U': "single", 'E': "double"}[c])
			default:
				f.raise = toggle(f.raise, map[byte]string{'X': "superscript", 'Y': "subscript"}[c])
			}
		case 'K':
			flush()
			n := 0
			for n < 6 && i+1+n < len(code) && strings.IndexByte("0123456789ABCDEFabcdef+-", code[i+1+n]) >= 0 {
				n++
			}
			f.color = hexColor(code[i+1 : i+1+n])
			i += n
		case '"':
			name, _, ok := strings.Cut(code[i+1:], `"`)
			if !ok {
				break
			}
			flush()
			i += len(name) + 1
			face, style, _ := strings.Cut(name, ",")
			if face != "-" && face != "" && utf8.ValidString(face) {
				f.name, f.family = face, ""
			}
			style = strings.ToLower(style)
			f.bold, f.italic = strings.Contains(style, "bold"), strings.Contains(style, "italic")
		default:
			if c < '0' || c > '9' {
				text.WriteByte(c)
				break
			}
			flush()
			n := i
			for n < len(code) && n < i+3 && code[n] >= '0' && code[n] <= '9' {
				n++
			}
			size, _ := strconv.Atoi(code[i:n])
			f.size = float64(max(1, min(409, size)))
			i = n - 1
		}
	}
	flush()
	return out
}

func toggle(now, to string) string {
	if now == to {
		return ""
	}
	return to
}
