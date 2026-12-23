package rtfdocx

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

const (
	maxPicts     = 2000
	maxPictBytes = 96 << 20 // all pictures together
	emuPerTwip   = 635
)

// image is a picture of the file: its relationship, and its size in twips.
type image struct {
	id, crop string
	w, h     int
}

// picture puts a picture in the text where it stood.
func (c *conv) picture(i int) error {
	im := c.readPicture(i)
	if im.id == "" {
		return nil
	}
	size := extent(im.w, im.h)
	n := strconv.Itoa(c.doc.ID())
	c.runRaw(`<w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent` + size + `/><wp:docPr id="` + n + `" name="Picture ` + n + `"/>` +
		im.graphic(size) + `</wp:inline></w:drawing>`)
	return nil
}

func extent(w, h int) string {
	return ` cx="` + strconv.Itoa(max(1, min(w, 100000))*emuPerTwip) + `" cy="` + strconv.Itoa(max(1, min(h, 100000))*emuPerTwip) + `"`
}

func (im image) graphic(size string) string {
	return `<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">` +
		`<pic:pic><pic:nvPicPr><pic:cNvPr id="0" name="image"/><pic:cNvPicPr/></pic:nvPicPr>` +
		`<pic:blipFill><a:blip r:embed="` + im.id + `"/>` + im.crop + `<a:stretch><a:fillRect/></a:stretch></pic:blipFill>` +
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext` + size + `/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>` +
		`</a:graphicData></a:graphic>`
}

// readPicture reads {\pict\pngblip\picwgoal4500 ... 89504e47...}.
func (c *conv) readPicture(i int) (im image) {
	end := c.d.match[i]
	pw, ph, gw, gh := 0, 0, 0, 0
	sx, sy := 100, 100
	var crop [4]int // left, top, right, bottom, in twips
	kind := ""
	var data []byte
	for j := i + 1; j < end; j++ {
		t := c.d.tk[j]
		size := max(0, min(1<<20, t.n))
		switch t.kind {
		case tGroupOpen:
			j = c.d.match[j]
		case tWord:
			switch t.name {
			case "picw":
				pw = size
			case "pich":
				ph = size
			case "picwgoal":
				gw = size
			case "pichgoal":
				gh = size
			case "picscalex":
				sx = max(1, min(1000, t.n))
			case "picscaley":
				sy = max(1, min(1000, t.n))
			case "piccropl":
				crop[0] = size
			case "piccropt":
				crop[1] = size
			case "piccropr":
				crop[2] = size
			case "piccropb":
				crop[3] = size
			case "wmetafile", "dibitmap":
				kind = t.name
			case "bin":
				data = append(data, t.text...)
			}
		case tText:
			data = hexDecode(data, t.text)
		}
		if c.pictBytes+len(data) > maxPictBytes {
			return
		}
	}
	if len(data) < 8 || c.picts >= maxPicts {
		return
	}
	c.pictBytes += len(data)
	c.picts++
	switch kind {
	case "wmetafile":
		if pw > 0 && ph > 0 { // in hundredths of a millimetre
			if gw == 0 || gh == 0 {
				gw, gh = pw*1440/2540, ph*1440/2540
			}
			data = append(placeable(gw, gh), data...)
		}
	case "dibitmap":
		data = bitmap(data)
	}
	if gw == 0 {
		gw = pw * 15 // pixels at 96 dpi to twips
	}
	if gh == 0 {
		gh = ph * 15
	}
	if gw == 0 || gh == 0 {
		gw, gh = 1500, 1500
	}
	if crop[0]+crop[2] >= gw || crop[1]+crop[3] >= gh {
		crop = [4]int{}
	}
	sum := sha256.Sum256(data)
	im.id = c.doc.Picture(fmt.Sprintf("pict:%x", sum[:12]), data)
	im.w, im.h = (gw-crop[0]-crop[2])*sx/100, (gh-crop[1]-crop[3])*sy/100
	if crop != [4]int{} {
		im.crop = "<a:srcRect"
		for k, side := range [4]string{"l", "t", "r", "b"} {
			im.crop += ` ` + side + `="` + strconv.Itoa(crop[k]*100000/[2]int{gw, gh}[k%2]) + `"`
		}
		im.crop += "/>"
	}
	return
}

// placeable is the header that gives a bare metafile its size, in twips.
func placeable(w, h int) []byte {
	b := binary.LittleEndian.AppendUint32(nil, 0x9AC6CDD7)
	for _, v := range []int{0, 0, 0, min(w, 32767), min(h, 32767), 1440, 0, 0} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	sum := uint16(0)
	for i := 0; i < len(b); i += 2 {
		sum ^= binary.LittleEndian.Uint16(b[i:])
	}
	return binary.LittleEndian.AppendUint16(b, sum)
}

// bitmap puts the header of a .bmp file before a bare bitmap.
func bitmap(dib []byte) []byte {
	if len(dib) < 40 {
		return nil
	}
	head := binary.LittleEndian.Uint32(dib)
	bits, used := binary.LittleEndian.Uint16(dib[14:]), binary.LittleEndian.Uint32(dib[32:])
	if head > 124 || used > 256 {
		return nil
	}
	if used == 0 && bits <= 8 {
		used = 1 << bits
	}
	if head == 40 && binary.LittleEndian.Uint32(dib[16:]) == 3 { // three masks follow
		used += 3
	}
	b := binary.LittleEndian.AppendUint32([]byte("BM"), uint32(14+len(dib)))
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint32(b, 14+head+4*used)
	return append(b, dib...)
}

// runRaw adds a run whose content is a drawing or another element we build here.
func (c *conv) runRaw(inner string) {
	c.closeRun()
	c.put(c.paraNow(), "<w:r>"+c.rPr(c.st.chp)+inner+"</w:r>")
}

// shape reads \shp: a picture, a text box or a simple figure at a place of its own.
// shortcut: a group of shapes gives only its texts, one after another, and figures
// other than the four below only their text; draw them if real files need it
func (c *conv) shape(i int) error {
	end := c.d.match[i]
	at := -1
	for j := i + 1; j < end; j++ {
		if c.d.tk[j].kind == tWord && c.d.tk[j].name == "shpinst" {
			at = j + 1
			break
		}
	}
	if at < 0 {
		return nil
	}
	end = c.closing(at)
	var box [4]int // left, top, right, bottom
	relH, relV, wrap, behind := "column", "paragraph", "none", "0"
	prop := map[string]string{}
	var im image
	text := ""
	for j := at; j < end; j++ {
		t := c.d.tk[j]
		if t.kind == tWord {
			n := max(-100000, min(100000, t.n))
			switch t.name {
			case "shpleft":
				box[0] = n
			case "shptop":
				box[1] = n
			case "shpright":
				box[2] = n
			case "shpbottom":
				box[3] = n
			case "shpbxpage", "shpbxmargin", "shpbxcolumn":
				relH = t.name[5:]
			case "shpbypage", "shpbymargin":
				relV = t.name[5:]
			case "shpwr":
				wrap = map[int]string{1: "topAndBottom", 2: "square", 4: "square", 5: "square"}[t.n]
			case "shpfblwtxt":
				if t.n == 1 {
					behind = "1"
				}
			}
			continue
		}
		if t.kind != tGroupOpen {
			continue
		}
		stop := c.d.match[j]
		k := j + 1
		if k < stop && c.d.tk[k].kind == tSymbol && c.d.tk[k].name == "*" {
			k++
		}
		if k < stop && c.d.tk[k].kind == tWord {
			switch c.d.tk[k].name {
			case "shptxt":
				sub := c.child(k+1, stop)
				if err := sub.run(); err != nil {
					return err
				}
				sub.flushPara()
				sub.settle(0)
				var b strings.Builder
				sub.writeBlocks(&b, sub.blocks)
				*c.wrote += b.Len()
				text += b.String()
			case "sp":
				name, value := c.shapeProp(k+1, stop)
				if name == "pib" && value > 0 {
					im = c.readPicture(value)
				} else if name != "" && value > 0 && len(prop) < 200 {
					prop[name] = c.plainText(value+2, c.d.match[value])
				}
			}
		}
		j = stop
	}
	for name, to := range map[string]*string{"posrelh": &relH, "posrelv": &relV} {
		if r := map[string]string{"0": "margin", "1": "page"}[prop[name]]; r != "" {
			*to = r
		}
	}
	w, h := box[2]-box[0], box[3]-box[1]
	if w < 0 || h < 0 || w+h == 0 {
		return nil
	}
	size := extent(w, h)
	graphic := ""
	if im.id != "" {
		graphic = im.graphic(size)
	} else {
		figure := map[string]string{"1": "rect", "2": "roundRect", "3": "ellipse", "20": "line", "202": "rect"}[prop["shapeType"]]
		if figure == "" && text == "" {
			return nil
		}
		fill, line := "<a:noFill/>", "<a:noFill/>"
		if prop["fFilled"] != "0" && figure != "line" {
			fill = shapeColor(prop["fillColor"], "FFFFFF")
		}
		if prop["fLine"] != "0" {
			line = shapeColor(prop["lineColor"], "000000")
		}
		weight, err := strconv.Atoi(prop["lineWidth"])
		if err != nil || weight < 0 || weight > 1<<20 {
			weight = 9525
		}
		if text != "" {
			text = "<wps:txbx><w:txbxContent>" + text + "</w:txbxContent></wps:txbx>"
		}
		insets := ""
		for _, side := range [][3]string{{"dxTextLeft", "lIns", "91440"}, {"dyTextTop", "tIns", "45720"}, {"dxTextRight", "rIns", "91440"}, {"dyTextBottom", "bIns", "45720"}} {
			v, err := strconv.Atoi(prop[side[0]])
			if err != nil || v < 0 || v > 1<<24 {
				v, _ = strconv.Atoi(side[2])
			}
			insets += " " + side[1] + `="` + strconv.Itoa(v) + `"`
		}
		graphic = `<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext` + size +
			`/></a:xfrm><a:prstGeom prst="` + orDefault(figure, "rect") + `"><a:avLst/></a:prstGeom>` + fill + `<a:ln w="` + strconv.Itoa(weight) + `">` + line + `</a:ln></wps:spPr>` + text +
			`<wps:bodyPr` + insets + `/></wps:wsp></a:graphicData></a:graphic>`
	}
	around := "<wp:wrapNone/>"
	switch wrap {
	case "topAndBottom":
		around = "<wp:wrapTopAndBottom/>"
	case "square":
		around = `<wp:wrapSquare wrapText="bothSides"/>`
	}
	n := c.doc.ID()
	c.runRaw(`<w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="` + strconv.Itoa(n) + `" behindDoc="` + behind +
		`" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="` + relH + `"><wp:posOffset>` + strconv.Itoa(box[0]*emuPerTwip) +
		`</wp:posOffset></wp:positionH><wp:positionV relativeFrom="` + relV + `"><wp:posOffset>` + strconv.Itoa(box[1]*emuPerTwip) + `</wp:posOffset></wp:positionV><wp:extent` + size +
		`/><wp:effectExtent l="0" t="0" r="0" b="0"/>` + around + `<wp:docPr id="` + strconv.Itoa(n) + `" name="Shape ` + strconv.Itoa(n) + `"/><wp:cNvGraphicFramePr/>` + graphic + `</wp:anchor></w:drawing>`)
	return nil
}

// closing gives the end of the group around token i.
func (c *conv) closing(i int) int {
	for ; i < c.hi && i < len(c.d.tk); i++ {
		switch c.d.tk[i].kind {
		case tGroupOpen:
			i = c.d.match[i]
		case tGroupClose:
			return i
		}
	}
	return min(i, len(c.d.tk))
}

// shapeProp reads {\sp{\sn name}{\sv value}}. It gives where the value is: its
// group, or the picture in it.
func (c *conv) shapeProp(lo, hi int) (name string, at int) {
	for j := lo; j < hi; j++ {
		if c.d.tk[j].kind != tGroupOpen {
			continue
		}
		end := c.d.match[j]
		if j+1 < end && c.d.tk[j+1].kind == tWord {
			switch c.d.tk[j+1].name {
			case "sn":
				name = c.plainText(j+2, end)
			case "sv":
				at = j
				for k := j + 2; name == "pib" && k < end; k++ {
					if c.d.tk[k].kind == tWord && c.d.tk[k].name == "pict" {
						return name, k - 1
					}
				}
			}
		}
		j = end
	}
	return name, at
}

// shapeColor writes a colour that the file gives as one number, blue first.
func shapeColor(v, def string) string {
	if n, err := strconv.ParseUint(v, 10, 24); err == nil {
		def = fmt.Sprintf("%02X%02X%02X", n&255, n>>8&255, n>>16)
	}
	return `<a:solidFill><a:srgbClr val="` + def + `"/></a:solidFill>`
}

// hexDecode adds the bytes of a line of hex digits.
// shortcut: a line with an odd number of digits loses the last; no program writes one
func hexDecode(out, s []byte) []byte {
	hi := -1
	for _, c := range s {
		v := 0
		switch {
		case c >= '0' && c <= '9':
			v = int(c - '0')
		case c >= 'a' && c <= 'f':
			v = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = int(c-'A') + 10
		default:
			continue
		}
		if hi < 0 {
			hi = v
		} else {
			out = append(out, byte(hi<<4|v))
			hi = -1
		}
	}
	return out
}
