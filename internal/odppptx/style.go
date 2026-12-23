package odppptx

import (
	"strings"
)

// chain is a style and its parents, closest first, ending with the default
// style of its family. A property is read from the first of them that has it.
type chain []*nd

// chain of a style name. Parent names loop in some files, so the walk stops.
func (d *doc) chain(name string) chain {
	if c, ok := d.cache[name]; ok {
		return c
	}
	var out chain
	family := ""
	seen := map[string]bool{}
	for cur := name; cur != "" && len(out) < 40; {
		if seen[cur] {
			break
		}
		seen[cur] = true
		s := d.sheet[cur]
		if s == nil {
			break
		}
		if family == "" {
			family = s.a("style:family")
		}
		out = append(out, s)
		cur = s.a("style:parent-style-name")
	}
	if family != "" {
		if def := d.def[family]; def != nil {
			out = append(out, def)
		}
	}
	d.cache[name] = out
	return out
}

// text is the chain that the text of a shape reads from: its character style,
// its paragraph style, the text style of the shape, then its graphic style.
func (d *doc) text(cs, ps, ts, gs string) chain {
	var out chain
	for _, name := range []string{cs, ps, ts, gs} {
		if name != "" {
			out = append(out, d.chain(name)...)
		}
	}
	return out
}

// get gives the first value of an attribute inside one kind of properties.
func (c chain) get(set, key string) string {
	for _, s := range c {
		for _, k := range s.kids {
			if k.name == set {
				if v := k.attr[key]; v != "" {
					return v
				}
			}
		}
	}
	return ""
}

// node gives the first element of a name inside one kind of properties.
func (c chain) node(set, name string) *nd {
	for _, s := range c {
		for _, k := range s.kids {
			if k.name == set {
				if v := k.find(name); v != nil {
					return v
				}
			}
		}
	}
	return nil
}

// present says whether any of the styles names a fill or a stroke at all, which
// tells a shape that says nothing from one that says "none".
func (c chain) present(set, key string) bool {
	for _, s := range c {
		if k := s.find(set); k != nil && k.attr[key] != "" {
			return true
		}
	}
	return false
}

// graphic, para and text are the usual three kinds of properties.
func (c chain) graphic(key string) string { return c.get("graphic-properties", key) }
func (c chain) para(key string) string    { return c.get("paragraph-properties", key) }
func (c chain) textp(key string) string   { return c.get("text-properties", key) }

// size gives the font size of a chain in points: a share is a share of the size
// that the style it stands in gives.
func (c chain) size() float64 {
	v := 12.0
	for i := len(c) - 1; i >= 0; i-- {
		one := chain{c[i]}
		if s := one.textp("fo:font-size"); s != "" {
			if p, ok := points(s, v); ok && p > 0 {
				v = min(p, 1000)
			}
		}
	}
	return v
}

// weight says whether the text of a chain is bold.
func (c chain) bold() bool {
	for _, one := range c {
		switch v := strings.ToLower(chain{one}.textp("fo:font-weight")); v {
		case "":
		case "bold", "bolder":
			return true
		default:
			if n, _, ok := split(v); ok {
				return n >= 600
			}
			return false
		}
	}
	return false
}

// italic says whether the text of a chain leans.
func (c chain) italic() bool {
	for _, one := range c {
		switch strings.ToLower(chain{one}.textp("fo:font-style")) {
		case "":
		case "italic", "oblique":
			return true
		default:
			return false
		}
	}
	return false
}

// font gives the family of the first font that the chain names.
func (d *doc) font(c chain) string {
	for _, s := range c {
		t := s.find("text-properties")
		if name := t.a("style:font-name"); name != "" {
			if family := d.family(name); family != "" {
				return family
			}
		}
		if family := d.family(t.a("fo:font-family")); family != "" {
			return family
		}
	}
	return ""
}

// family turns what a font is called into a name that a reader knows.
func (d *doc) family(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return ""
	}
	if face := d.fonts[name]; face != nil {
		name = face.a("svg:font-family")
	} else if i := strings.IndexByte(name, ','); i >= 0 {
		name = name[:i]
	}
	name = strings.Trim(strings.TrimSpace(name), `'"`)
	if i := strings.IndexByte(name, ','); i >= 0 {
		name = name[:i]
	}
	return strings.Trim(strings.TrimSpace(name), `'"`)
}

// align turns the alignment of a paragraph into what DrawingML calls it.
func align(v string) string {
	switch v {
	case "start", "left":
		return "l"
	case "center":
		return "ctr"
	case "end", "right":
		return "r"
	case "justify":
		return "just"
	}
	return ""
}
