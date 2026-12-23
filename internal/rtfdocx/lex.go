package rtfdocx

import "github.com/itsgiahung/topdf/internal/ooxml"

// Kinds of token.
const (
	tGroupOpen  = '{'
	tGroupClose = '}'
	tWord       = 'w' // a control word, such as \b or \fs24
	tSymbol     = 's' // a control symbol, such as \' or \*
	tText       = 't' // plain text, still in the file's code page
)

type token struct {
	kind byte
	name string // of a control word or symbol
	n    int    // its number, when it has one
	hasN bool
	text []byte
}

const (
	maxTokens = 1 << 20  // the biggest sample of 1.8 MB makes 272 000 tokens
	maxDepth  = 256      // groups inside groups
	maxText   = 96 << 20 // of the document that is written
)

// doc holds the tokens of a file and, for every group, where it ends. Handing a
// whole destination its own token range keeps the state machine small.
type doc struct {
	tk    []token
	match []int // index of the '}' of each '{', else -1
}

func tokenize(s []byte) (*doc, error) {
	d := &doc{tk: make([]token, 0, len(s)/6+8)}
	var open []int
	for i := 0; i < len(s); {
		if len(d.tk) >= maxTokens {
			return nil, ooxml.ErrTooBig
		}
		c := s[i]
		switch {
		case c == '{':
			i++
			open = append(open, len(d.tk))
			if len(open) > maxDepth {
				return nil, ooxml.ErrBroken
			}
			d.tk = append(d.tk, token{kind: tGroupOpen})
			d.match = append(d.match, -1)
		case c == '}':
			i++
			if len(open) == 0 {
				return d, nil // what follows the end of the document is not part of it
			}
			at := open[len(open)-1]
			open = open[:len(open)-1]
			d.match[at] = len(d.tk)
			d.tk = append(d.tk, token{kind: tGroupClose})
			d.match = append(d.match, -1)
		case c == '\\':
			i++
			if i >= len(s) {
				continue
			}
			if s[i] == '\r' || s[i] == '\n' {
				// A backslash before a line break means \par.
				i++
				d.tk = append(d.tk, token{kind: tWord, name: "par"})
				d.match = append(d.match, -1)
				continue
			}
			var t token
			t, i = controlWord(s, i)
			if t.kind == 0 {
				continue // \' without its two digits
			}
			d.tk = append(d.tk, t)
			d.match = append(d.match, -1)
			if t.name == "bin" && t.hasN && t.n > 0 {
				// \binN is followed by N raw bytes.
				n := min(t.n, len(s)-i)
				d.tk[len(d.tk)-1].text = s[i : i+n]
				i += n
			}
		case c == '\r' || c == '\n':
			// A line break in the source is not text.
			i++
		default:
			start := i
			for i < len(s) {
				b := s[i]
				if b == '\\' || b == '{' || b == '}' || b == '\r' || b == '\n' {
					break
				}
				i++
			}
			d.tk = append(d.tk, token{kind: tText, text: s[start:i]})
			d.match = append(d.match, -1)
		}
	}
	// A file that was cut short still prints as far as it goes.
	for i := len(open) - 1; i >= 0; i-- {
		d.match[open[i]] = len(d.tk)
		d.tk = append(d.tk, token{kind: tGroupClose})
		d.match = append(d.match, -1)
	}
	return d, nil
}

// controlWord reads what follows a backslash at s[i] and gives the token and the
// index after it. kind 0 means the file is cut short.
func controlWord(s []byte, i int) (token, int) {
	c := s[i]
	if c < 'a' || c > 'z' && (c < 'A' || c > 'Z') {
		if c == '\'' {
			i++
			v, n := hex2(s, i)
			if n == 0 {
				return token{}, i
			}
			return token{kind: tSymbol, name: "'", n: v, hasN: true}, i + 2
		}
		i++
		return token{kind: tSymbol, name: string(c)}, i
	}
	start := i
	for i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z') {
		i++
	}
	t := token{kind: tWord, name: string(s[start:i])}
	neg := false
	if i+1 < len(s) && s[i] == '-' && s[i+1] >= '0' && s[i+1] <= '9' {
		neg = true
		i++
	}
	num := 0
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if digits < 9 {
			num = num*10 + int(s[i]-'0')
		}
		digits++
		i++
	}
	if digits > 0 {
		t.n, t.hasN = num, true
		if neg {
			t.n = -num
		}
	}
	if i < len(s) && s[i] == ' ' {
		i++ // the space only ends the control word
	}
	return t, i
}

func hex2(s []byte, i int) (int, int) {
	if i+2 > len(s) {
		return 0, 0
	}
	v := 0
	for _, c := range s[i : i+2] {
		switch {
		case c >= '0' && c <= '9':
			v = v<<4 | int(c-'0')
		case c >= 'a' && c <= 'f':
			v = v<<4 | int(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v<<4 | int(c-'A'+10)
		default:
			return 0, 0
		}
	}
	return v, 2
}
