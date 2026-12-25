# Guide

## Get the program

Without Go, download one file from [Releases](https://github.com/itsgiahung/topdf/releases/latest). Nothing else is installed.

| System | File |
| --- | --- |
| Linux, PC / ARM | `topdf-linux-amd64` / `topdf-linux-arm64` |
| Windows, PC / ARM | `topdf-windows-amd64.exe` / `topdf-windows-arm64.exe` |
| macOS, Intel / Apple chip | `topdf-darwin-amd64` / `topdf-darwin-arm64` |

```bash
curl -LO https://github.com/itsgiahung/topdf/releases/latest/download/topdf-linux-amd64
curl -LO https://github.com/itsgiahung/topdf/releases/latest/download/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
chmod +x topdf-linux-amd64
```

With Go 1.27 or newer:

```bash
go install github.com/itsgiahung/topdf/cmd/topdf@latest
```

## Command line

```bash
topdf letter.doc letter.pdf          # one file
topdf -paper letter list.xlsx list.pdf  # Letter, for sheets that name no paper size
topdf -skip-blank list.xlsx list.pdf    # no blank pages from sheets, to save paper
topdf - - < sheet.xlsx > sheet.pdf   # - is standard input or output
topdf --version
```

From version 0.2.0:

```bash
topdf -d pdf *.doc *.docx      # every file into the folder pdf
topdf serve                    # HTTP on 127.0.0.1:8080
topdf serve 0.0.0.0:8080       # for other computers
```

`-d` goes on after a file that fails and exits with code 1. Two files with one name, such as `a.doc` and `a.docx`, give `a.pdf` and `a-2.pdf`.

Exit code 0: done. 1: the file could not be converted, the reason is on standard error. 2: wrong arguments.

Many files, four at a time:

```bash
ls *.doc *.docx | xargs -P 4 -I {} topdf {} {}.pdf
```

PowerShell:

```powershell
Get-ChildItem *.docx | ForEach-Object { .\topdf.exe $_.Name "$($_.BaseName).pdf" }
```

## As a web service

`topdf serve` has a page to upload a file at `/`, and:

```bash
curl -F file=@letter.doc http://127.0.0.1:8080/pdf -o letter.pdf
curl --data-binary @sheet.xlsx http://127.0.0.1:8080/pdf -o sheet.pdf
curl http://127.0.0.1:8080/health
```

| Answer | Meaning |
| --- | --- |
| 200 | the PDF |
| 400 | no file in the request |
| 413 | larger than 32 MB |
| 415 | has a password, or not one of the formats |
| 422 | damaged, too big to lay out, or over 2 minutes |

Two conversions run at once, the others wait. **There is no password and no TLS.** It listens on this computer only unless you name another address; before opening it to others, put it behind a proxy that asks who they are.

## In a Go program

```bash
go get github.com/itsgiahung/topdf
```

`topdf.Convert(ctx, file)` takes the bytes of a file and gives the bytes of a PDF. The kind is found from the content.

| Error | Meaning |
| --- | --- |
| `topdf.ErrPassword` | the file asks for a password |
| `topdf.ErrUnsupported` | not one of the ten formats |
| the error of `ctx` | cancelled or out of time |
| anything else | damaged, or too big |

`topdf.OldVietnamese(ctx, file)` tells whether the text was typed in `.VnTime` or `VNI-Times`. `Convert` reads such text anyway; use this to warn that other programs will not.

Runnable examples, an upload server among them, are in [the package documentation](https://pkg.go.dev/github.com/itsgiahung/topdf).

## In a server

Files from strangers are the normal case. Do these four:

1. **Limit the upload size** (`http.MaxBytesReader`).
2. **Limit how many conversions run at once.** One may take up to 512 MB.
3. **Give each a deadline** with `context.WithTimeout`. The layout engine stops itself after 2 minutes at the latest.
4. **Give the process a cache folder** it may write, or every new process spends a second compiling the engine again. It is `opencapt-topdf` in the user's cache folder.

topdf opens nothing outside the file and never runs macros. It is not a sandbox for the whole process: on a public service, also run it as a user with no rights of its own.

## Fonts

Installed fonts are used. Where Office's fonts are missing, built-in stand-ins with the same widths take their place, so lines break where they do in Word. A script the machine has no font for (Chinese, Japanese, Thai, ...) needs that font installed; in a container, add for example the Noto fonts.

## When a file comes out wrong

1. Compare with what Office shows, not with another converter.
2. If lines break elsewhere, install the fonts that `topdf` names on standard error, or in Go `Options.MissingFont`. It names only those without a stand-in of the same widths.
3. Open an issue with the file, or a small one with the same fault, without private text, and a picture of the right result. State the version (`topdf --version`).

What is known to be missing is listed in the [README](../README.md#limits-and-details).
