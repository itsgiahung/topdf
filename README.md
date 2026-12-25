# topdf

[![CI](https://github.com/itsgiahung/topdf/actions/workflows/ci.yml/badge.svg)](https://github.com/itsgiahung/topdf/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/itsgiahung/topdf.svg)](https://pkg.go.dev/github.com/itsgiahung/topdf)
[![Licence](https://img.shields.io/badge/licence-Apache--2.0-blue)](LICENSE)

**Drop in a Word, Excel or PowerPoint file. Get a PDF. No Office, no LibreOffice, no setup.**

One small program or one Go package, no cgo, for Linux, Windows, macOS and Android. Even a `.doc` from 1997 typed in an old Vietnamese font comes out readable.

**English** · [Tiếng Việt](README.vi.md) · [Guide](docs/guide.md) · [Download](https://github.com/itsgiahung/topdf/releases/latest)

![topdf converting a .doc, a sheet and a slide in a terminal](docs/samples/demo.gif)

## Why topdf

- **One file to install.** The layout engine and stand-in fonts are inside. No office suite, no server, no container.
- **10 formats**, the old binary `.doc` `.xls` `.ppt` and OpenDocument too.
- **Three ways to use it:** a command, many files at once, or a web service with one line.
- **Made for files from strangers:** nothing outside the file is opened, macros never run, time and memory are bounded.
- **Measured, not claimed:** [the numbers and how to repeat them](docs/measurements.md), the weak spots included.

```bash
topdf letter.doc letter.pdf      # one file
topdf -d pdf *.docx *.xlsx       # many at once
topdf serve                      # open http://127.0.0.1:8080 and upload
```

`-d` and `serve` come with version 0.2.0.

![A Vietnamese notice from a .doc file, a payroll sheet and a slide with a chart, as topdf draws them](docs/samples/pages.png)

<sub>Made by topdf from the three files in [docs/samples](docs/samples).</sub>

| | |
| --- | --- |
| **Reads** | `.docx` `.doc` `.rtf` `.odt` · `.xlsx` `.xls` `.ods` · `.pptx` `.ppt` `.odp`. The kind is found from the content, not from the name. |
| **Needs** | nothing on the machine: the layout engine and stand-in fonts are inside |
| **Fast** | a letter in about 0.2 s, about 100 MB of memory |
| **Safe with strangers' files** | nothing outside the file is opened, macros never run, time and memory are bounded |
| **Vietnamese** | old `.VnTime` and `VNI-Times` text is turned to Unicode |

## Old Vietnamese fonts

Many Vietnamese documents from before Unicode are typed in `.VnTime` or `VNI-Times`. Without those fonts they open as nonsense; topdf turns the text into Unicode.

![The same .doc without the old fonts: LibreOffice shows nonsense, topdf shows Vietnamese](docs/samples/old-fonts.png)

## Install

Download one file for Linux, Windows or macOS from [Releases](https://github.com/itsgiahung/topdf/releases/latest), or:

```bash
go install github.com/itsgiahung/topdf/cmd/topdf@latest   # needs only Go 1.27, no Rust
```

## Use

```bash
topdf letter.doc letter.pdf
topdf - - < sheet.xlsx > sheet.pdf
```

In a Go program (`go get github.com/itsgiahung/topdf`):

```go
pdf, err := topdf.Convert(ctx, file) // []byte in, []byte out
switch {
case errors.Is(err, topdf.ErrPassword):    // the file asks for a password
case errors.Is(err, topdf.ErrUnsupported): // none of the kinds above
case err != nil:                           // damaged, too big, or ctx ended
}
```

Your program grows by about 19 MB: 9 MB of fonts, 3 MB of code and 2 MB of the Word engine, the rest is what runs the engine.

The [guide](docs/guide.md) has downloads, the command line, servers, fonts and errors.

## How good is it?

Share of files with as many pages as the reference:

| Files | topdf | LibreOffice | office2pdf |
| --- | --- | --- | --- |
| 180 `.docx`, against Microsoft Word | **99%** | 97% | not measured |
| 99 `.pptx`, against PowerPoint | 100% | 100% | not measured |
| 125 `.xlsx`, against Excel | **92%** | 90% | not measured |
| 70 `.docx` from the web, against Word's own PDF | **87%** | 76% | 67% |
| 22 `.doc` from the web, against Word's own PDF | **91%** | 64% | does not read them |
| 62 `.pptx` from the web, against PowerPoint's own PDF | 98% | 98% | 98% |

On [office2pdf](https://github.com/developer0hye/office2pdf)'s own 429 test files, with LibreOffice as the reference:

| Files | topdf | office2pdf |
| --- | --- | --- |
| 185 `.docx` | **95%** | 93% |
| 139 `.xlsx` | **89%** | 81% |
| 105 `.pptx` | 100% | 100% |

The first three rows are files that topdf was tuned on. With slides from the web LibreOffice puts words and pictures closer to PowerPoint than topdf does. Sheets and right-to-left text are weaker than Word files. [All measurements](docs/measurements.md), with what still comes out wrong and how to repeat them.

## Limits and details

- **Time:** measured on a desktop computer: a letter 0.2 s, a sheet of 2,000 rows by 8 columns 1.6 s. The very first file takes one to two seconds more, because the engine is turned into machine code.
- **Memory:** about 70 to 90 MB for a letter or a few slides, 150 MB for that sheet, 350 MB for a big presentation, and 180 MB for the very first file. The engine may take 512 MB at most for one document. Limit how many run at once.
- **Disk:** that machine code, 20 MB, is kept in `opencapt-topdf` in the user's cache folder (`~/.cache`, `%LocalAppData%`). It can be deleted at any time, and without such a folder every new process does the work again.
- **Strangers' files:** nothing outside the file is ever opened, macros are never run, and time and memory are bounded. `ctx` stops a conversion.
- **Fonts:** the installed fonts are used. Without Office's fonts, Liberation and Carlito stand in for Times New Roman, Arial, Courier New and Calibri, with the same widths; both are built in. About 30 other fonts of Windows and Office (Cambria, Verdana, Tahoma, Segoe UI, Aptos…) get a stand-in made on the spot: a free font with the letter widths and line heights of the real one, so lines and pages end where they do in Word. Bullets and ticks of Symbol and Wingdings are fitted the same way.

Not drawn, or only roughly:

- hatched and patterned fills (a plain colour stands in), dashed outlines of some shapes;
- some ring, radar and bubble charts, 3-D charts in PowerPoint and Excel files, and several chart kinds in one chart other than lines over bars or areas;
- SmartArt without its saved picture, and pictures in Word files that a web site made of a web page;
- on a Word page with comments, floating drawings are not shrunk along with the text.

Text in the old Vietnamese fonts (`.VnTime`, `VNI-Times`) needs no font installed: it is turned to Unicode and drawn as Times New Roman, Arial or Courier New.

## How it works

Everything becomes a `.docx`, which [docxide-pdf](https://crates.io/crates/docxide-pdf) (Rust, Apache-2.0) draws. That engine is built into the Go program as WebAssembly and runs in its own closed memory.

| Folder | Turns |
| --- | --- |
| `internal/msdoc`, `rtfdocx`, `odtdocx` | `.doc`, `.rtf`, `.odt` into `.docx` |
| `internal/msxls`, `odsxlsx`, then `xlsxdocx` | `.xls`, `.ods` into `.xlsx`, and that into pages of a `.docx` |
| `internal/msppt`, `odppptx`, then `pptxdocx` | `.ppt`, `.odp` into `.pptx`, and that into pages of a `.docx` |
| `internal/drawml` | shapes, tables and charts |
| `internal/docxpdf` | `.docx` into PDF |
| `internal/docxpdf/wasm` | how the engine is built: `build.sh` makes `docxide.wasm.gz`, our changes are in `docxide.patch` and `roxmltree.patch`; change docxide-pdf under `_scratch`, then run `mkpatch.sh` and `build.sh` |

`go test ./...` runs all tests. [testdata/features](testdata/features) holds the same made-up content in all ten formats, with many features each; `make.py` there writes them again.

## Project

[Changes](CHANGELOG.md) · [How to contribute](CONTRIBUTING.md) · [Reporting a security fault](SECURITY.md)

topdf is young: versions below 1.0 may change the API.

## A file comes out wrong?

Open an issue with the file, or a small one that shows the same fault, and a PDF or picture of how Office shows it. Take names and private text out first. Say which fonts are installed if lines break at other places.

## Licence

[Apache-2.0](LICENSE): use it in open and closed programs, and keep the notices. It contains work of others, above all docxide-pdf: see [NOTICE](NOTICE). Whoever passes on a program with topdf inside passes on [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) too. Changes sent to this project come under the same licence.
