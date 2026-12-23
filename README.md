# topdf

Word, Excel and PowerPoint files to PDF: one program, or one Go package. It needs no Microsoft Office, no LibreOffice and no cgo, and runs on Linux, Windows, macOS and Android.

It reads `.docx`, `.xlsx`, `.pptx`, `.doc`, `.xls`, `.ppt`, `.odt`, `.ods`, `.odp` and `.rtf`. The kind is found from the content of the file, not from its name.

![A Vietnamese notice from a .doc file, a sheet with a chart and a slide, as topdf draws them](docs/samples/pages.png)

These pages come from the files in [docs/samples](docs/samples). [How good is it?](docs/measurements.md) has the measurements and a comparison with LibreOffice and office2pdf.

## As a program

```bash
CGO_ENABLED=0 go build ./cmd/topdf   # in this folder; needs only Go 1.27, no Rust
./topdf letter.doc letter.pdf
./topdf - - < letter.doc > letter.pdf
```

## As a Go package

```bash
go get github.com/itsgiahung/topdf   # once the module is published
```

```go
pdf, err := topdf.Convert(ctx, file) // []byte in, []byte out
switch {
case errors.Is(err, topdf.ErrPassword):    // the file asks for a password
case errors.Is(err, topdf.ErrUnsupported): // none of the kinds above
case err != nil:                           // damaged, too big, or ctx ended
}
```

Your program grows by about 19 MB: 9 MB of fonts, 3 MB of code and 2 MB of the Word engine, the rest is what runs the engine.

## What to expect

- **Time:** measured on a desktop computer: a letter 0.2 s, a sheet of 2,000 rows by 8 columns 1.6 s. The very first file takes about a second more, because the engine is turned into machine code.
- **Memory:** about 70 to 90 MB for a letter or a few slides, 150 MB for that sheet, 350 MB for a big presentation, and 240 MB for the very first file. The engine may take 512 MB at most for one document. Limit how many run at once.
- **Disk:** that machine code, 20 MB, is kept in `opencapt-topdf` in the user's cache folder (`~/.cache`, `%LocalAppData%`). It can be deleted at any time, and without such a folder every new process does the work again.
- **Strangers' files:** nothing outside the file is ever opened, macros are never run, and time and memory are bounded. `ctx` stops a conversion.
- **Fonts:** the installed fonts are used. Without Office's fonts, Liberation and Carlito stand in for Times New Roman, Arial, Courier New and Calibri, with the same widths; both are built in. About 30 other fonts of Windows and Office (Cambria, Verdana, Tahoma, Segoe UI, Aptos…) get a stand-in made on the spot: a free font with the letter widths and line heights of the real one, so lines and pages end where they do in Word. Bullets and ticks of Symbol and Wingdings are fitted the same way.
- **Likeness:** on 119 Word files, compared with the PDFs Microsoft Word made of them, 96% have as many pages and 90% of the words stand at the same place; in Latin, Greek or Cyrillic letters it is 99% and 97%. These files were also used to develop it. Formulas, and Chinese or Arabic text without the right fonts, are further off. Excel, PowerPoint and the old formats have only been compared with LibreOffice: see [the measurements](docs/measurements.md).

Not drawn, or only roughly: pictures in Word files that a web site made of a web page, SmartArt without its saved picture, 3-D charts in PowerPoint and Excel files, and several chart kinds in one chart other than lines over bars or areas.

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

`go test ./...` runs all tests.

## A file comes out wrong?

Open an issue with the file, or a small one that shows the same fault, and a PDF or picture of how Office shows it. Take names and private text out first. Say which fonts are installed if lines break at other places.

## Licence

[Apache-2.0](LICENSE): use it in open and closed programs, and keep the notices. It contains work of others, above all docxide-pdf: see [NOTICE](NOTICE). Whoever passes on a program with topdf inside passes on [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) too. Changes sent to this project come under the same licence.
