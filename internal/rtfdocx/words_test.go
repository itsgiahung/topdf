package rtfdocx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

// Every control word that the reader knows, in one file: it has to give a
// document that keeps the words and the looks.
func TestControlWords(t *testing.T) {
	doc := `{\rtf1\ansi\ansicpg1258\deff0\uc1{\fonttbl{\f0\froman\fcharset0 Times New Roman;}{\f1\fswiss Arial;}{\f2\fmodern Courier New;}}
{\colortbl;\red255\green0\blue0;\red0\green0\blue255;}{\stylesheet{\s0 Normal;}{\s1\b\fs32 Heading 1;}{\*\cs2\i Strong;}}
\paperw11906\paperh16838\margl1134\margr1134\margt1134\margb1134\gutter0\widowctrl\facingp\headery567\footery567
\sectd\sbkpage\pgnstarts3\pgnrestart\titlepg\cols2\colsx720\marglsxn1000\margrsxn1000\margtsxn1000\margbsxn1000\guttersxn0\pgwsxn11906\pghsxn16838
{\headerr right head\par}{\headerl left head\par}{\headerf first head\par}{\footerr foot \chpgn \chdate \chtime \chdpl \chdpa\par}{\footerl even\par}{\footerf one\par}
\pard\plain\s1 Title words\par
\pard\plain\cs2 {\b bold} {\i italic} {\strike struck} {\striked1 twice} {\caps caps} {\scaps small} {\v hidden} {\outl out} {\shad shade} {\embo up} {\impr in}
{\super two}{\sub low}{\nosupersub flat}{\up6 raised}{\dn6 sunk}{\cf1 red}{\cb2 onblue}{\chcbpat2 pat}{\highlight2 marked}{\expndtw20 wide}{\expnd4 wider}{\charscalex150 broad}{\kerning2 kern}{\ul\ulc1 under}{\ulnone none}
{\uldb double}{\ulth thick}{\uld dotted}{\uldash dash}{\uldashd dd}{\uldashdd ddd}{\ulwave wave}{\ulhwave heavy}{\ulthd td}{\ulthdashdd tdd}{\ulw word}{\ul0 off}
{\rtlch\af1\afs28\ab arabic}{\ltrch latin}{\chbrdr\brdrs\brdrw10\brsp20\brdrcf1 boxed}\par
\pard\qc middle\par\pard\qr right\par\pard\qj justified\par\pard\qd spread\par\pard\ql left\par
\pard\li720\ri720\fi-360\sb120\sa120\sl360\slmult1\keepn\keep\pagebb\nowidctlpar indented\par
\pard\lin720\rin720\fin360\sl-280\widctlpar exact\par\pard\rtlpar right to left\par\pard\ltrpar\contextualspace\sbauto1\saauto1\outlinelevel0 outline\par
\pard\tqr\tldot\tx1000\tqc\tlhyph\tx2000\tqdec\tlul\tx3000\tqb\tlth\tx4000\tql\tleq\tx5000\tlnone\tx6000 a\tab b\tab c\par
\pard\brdrt\brdrs\brdrl\brdrdb\brdrb\brdrdot\brdrr\brdrdash\cbpat2 framed\par
\pard\box\brdrhair hair\par\pard\brdrt\brdrsd\brdrb\brdrth\brdrl\brdrwavy\brdrr\brdrdashsm more\par\pard\brdrt\brdrnone none\par
\pard\dropcapli2\dropcapt1 D\par
\pard one\line two\softline three\emdash\endash\lquote q\rquote\ldblquote r\rdblquote\bullet\emspace\enspace\qmspace\~\_\-\zwj\zwnj \u7879?\'e0\par
\trowd\trgaph108\trleft-108\trrh400\trhdr\trkeep\trqc\trpaddl100\trpaddt50\trpaddr100\trpaddb50\trbrdrt\brdrs\trbrdrl\brdrs\trbrdrb\brdrs\trbrdrr\brdrs\trbrdrh\brdrs\trbrdrv\brdrs
\clvertalc\clbrdrt\brdrs\clbrdrl\brdrs\clbrdrb\brdrs\clbrdrr\brdrs\clcbpat2\clpadt20\clpadl20\clpadr20\clpadb20\clmgf\cellx2000\clmrg\clvertalb\cellx4000\clvmgf\clvertalt\cellx6000
\pard\intbl merged\cell\cell tall\cell\row
\trowd\trql\trrh-300\cellx2000\cellx4000\clvmrg\cellx6000\pard\intbl\itap1 x\cell y\cell\cell\row
\trowd\trqr\cellx6000\pard\intbl last\cell\row
\pard\sect\sectd\sbkcol next column\par\sect\sectd\sbkeven even page\par\sect\sectd\sbkodd odd page\par\sect\sectd\sbknone\pgncont\lndscpsxn\sectnum same page\column after\page last page\par}`
	out, err := ToDocx([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	check(t, []byte(doc), "control words")
	all := unpackAll(t, out)
	for _, want := range []string{
		"Title words", "bold", "merged", "last page", "right head", "first head",
		"<w:b/>", "<w:i/>", "<w:strike/>", "<w:dstrike/>", "<w:caps/>", "<w:smallCaps/>", "<w:vanish/>",
		`w:val="superscript"`, `w:val="subscript"`, `w:val="FF0000"`, `w:val="double"`, `w:val="wave"`,
		`<w:jc w:val="center"/>`, "<w:pageBreakBefore/>", "<w:keepNext/>", "<w:gridSpan", "<w:vMerge", "<w:tblHeader/>",
		`w:val="evenPage"`, `w:val="oddPage"`, `w:val="continuous"`, "<w:cols ", "ệ",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %s", want)
		}
	}
}

// unpackAll gives the text of every part of a document in one string.
func unpackAll(t *testing.T, docx []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(&all, r)
		r.Close()
	}
	return all.String()
}
