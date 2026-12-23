package msxls

import (
	"slices"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// The records we read, from the tables of [MS-XLS] 2.1.7.
const (
	recBlank         = 0x0201
	recBlank2        = 0x0001 // BIFF2
	recBof           = 0x0809
	recBoolErr       = 0x0205
	recBoolErr2      = 0x0005 // BIFF2
	recBoundSheet    = 0x0085
	recCodePage      = 0x0042
	recColInfo       = 0x007D
	recCF            = 0x01B1
	recCF12          = 0x087A
	recCFEx          = 0x087B
	recCondFmt       = 0x01B0
	recCondFmt12     = 0x0879
	recContinue      = 0x003C
	recDate1904      = 0x0022
	recDefColWidth   = 0x0055
	recDefRowHeight  = 0x0225
	recDrawing       = 0x00EC
	recDrawingGroup  = 0x00EB
	recEOF           = 0x000A
	recExternSheet   = 0x0017
	recFilePass      = 0x002F
	recFont          = 0x0031
	recFormat        = 0x041E
	recFormatOld     = 0x001E
	recFormula       = 0x0006 // also BIFF2
	recFormula8      = 0x0206
	recFooter        = 0x0015
	recHBreaks       = 0x001B
	recHCentre       = 0x0083
	recHeader        = 0x0014
	recInteger2      = 0x0002 // BIFF2
	recLabel         = 0x0204
	recLabel2        = 0x0004 // BIFF2
	recLabelSST      = 0x00FD
	recMarginBottom  = 0x0029
	recMarginLeft    = 0x0026
	recMarginRight   = 0x0027
	recMarginTop     = 0x0028
	recMergeCells    = 0x00E5
	recMulBlank      = 0x00BE
	recMulRK         = 0x00BD
	recName          = 0x0018
	recNumber        = 0x0203
	recNumber2       = 0x0003 // BIFF2
	recObj           = 0x005D
	recPalette       = 0x0092
	recPrintGrid     = 0x002B
	recPrintHeadings = 0x002A
	recRK            = 0x027E
	recRString       = 0x00D6
	recRow           = 0x0208
	recSST           = 0x00FC
	recSetup         = 0x00A1
	recStandardWidth = 0x0099
	recString        = 0x0207
	recSupBook       = 0x01AE
	recTxo           = 0x01B6
	recVCentre       = 0x0084
	recVBreaks       = 0x001A
	recWindow2       = 0x023E
	recWSBool        = 0x0081
	recXF            = 0x00E0
)

// maxWork bounds the work on a crafted file, where a few bytes can ask for the
// same thing millions of times. A large real workbook uses a tenth of it.
const maxWork = 1 << 27

// record is one BIFF record of the stream.
type record struct {
	kind int
	body []byte
	at   int // offset in the stream
}

// records splits a BIFF stream into its records; a last one cut short is left out.
func records(data []byte) []record {
	var out []record
	at := 0
	for len(data) >= 4 {
		n := cfb.U16(data, 2)
		body := cfb.Cut(data, 4, n)
		if body == nil {
			break
		}
		out = append(out, record{cfb.U16(data, 0), body, at})
		data = data[4+n:]
		at += 4 + n
	}
	return out
}

// sub gives the records that start in data[from:to].
func sub(all []record, from, to int) []record {
	place := func(r record, at int) int { return r.at - at }
	first, _ := slices.BinarySearchFunc(all, from, place)
	last, _ := slices.BinarySearchFunc(all, to, place)
	return all[first:last]
}

// primary gives the records of the first substream, without the chart and
// embedded substreams that may follow it.
func primary(all []record) []record {
	var out []record
	depth := 0
	for _, r := range all {
		switch {
		case isBOF(r):
			depth++
			if depth == 1 {
				out = append(out, r)
			}
		case r.kind == recEOF:
			if depth == 1 {
				out = append(out, r)
			}
			depth--
			if depth <= 0 {
				return out
			}
		case depth == 1:
			out = append(out, r)
		}
	}
	return out
}

// isBOF tells whether a record starts a substream.
func isBOF(r record) bool {
	return r.kind == recBof || r.kind == 0x0409 || r.kind == 0x0209 || r.kind == 0x0009
}

// version turns the word of a BOF record into 20, 30, 40, 50 or 80.
func version(word int) int {
	switch word {
	case 0x0600:
		return 80
	case 0x0500:
		return 50
	case 0x0400:
		return 40
	case 0x0300:
		return 30
	case 0x0200, 0x0002:
		return 20
	}
	return 0
}

// letters gives the name of a column, from 1 for A.
func letters(n int) string {
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('A' + n%26)}, b...)
		n /= 26
	}
	if len(b) == 0 {
		return "A"
	}
	return string(b)
}

// ref gives the A1 name of a cell, both counted from 0.
func ref(row, col int) string { return letters(col+1) + itoa(row+1) }

// itoa writes a small number without the weight of strconv.
func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
