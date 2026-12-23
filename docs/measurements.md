# How good is it?

Measured on 23 December 2026 with topdf at commit 3448c72, office2pdf 0.12.1 and LibreOffice 26.8.3, on one Linux desktop with the same fonts for all. Each program ran with its default settings.

What the columns mean:

- **Pages:** files with as many pages as the reference.
- **Words:** words of the reference that are in the PDF.
- **Place:** words that stand on the same page, within 6 points (2 mm) of the same place.
- **95%:** files with at least 95% of their words in place.
- **Look:** likeness of the first 5 pages as pictures, from 0 to 1.

Left out: 1 Word file whose reference PDF is damaged, and 17 sheets and slides for which we have no LibreOffice PDF.

Words, place and look are means over the files; a file that was not converted counts as 0.

## Word files, against PDFs made by Microsoft Word

119 `.docx` files picked at random from the tests of [docxide-pdf](https://github.com/sverrejb/docxide-pdf), which come with Word's own PDF.

| All 119 | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- |
| **topdf** | 95.8% | 96.7% | 90.3% | 79.8% | 0.879 |
| LibreOffice | 83.2% | 93.3% | 57.5% | 37.0% | 0.606 |
| office2pdf | 73.1% | 89.2% | 29.2% | 8.4% | 0.397 |

| The 106 in Latin, Greek or Cyrillic letters | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- |
| **topdf** | 99.1% | 99.1% | 96.5% | 86.8% | 0.921 |
| LibreOffice | 85.8% | 96.8% | 61.8% | 41.5% | 0.632 |
| office2pdf | 76.4% | 91.8% | 32.3% | 9.4% | 0.424 |

**Not a neutral test:** the engine inside topdf was developed with these files, and we tuned topdf on them too. Expect less on files it has never seen. Arabic, Persian and Dhivehi files are the weakest: some lose most of their words.

## Other files, against LibreOffice

We have no PDFs from Excel or PowerPoint, so these numbers say how close a program is to LibreOffice, not to Office. LibreOffice has no row because it is the reference.

| Files | | Converted | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 114 `.xlsx`, public test files | **topdf** | 114 | 87.7% | 85.9% | 69.2% | 56.1% | 0.635 |
| | office2pdf | 113 | 80.7% | 79.0% | 38.6% | 25.4% | 0.375 |
| 85 `.pptx`, public test files | **topdf** | 85 | 100% | 91.7% | 67.9% | 42.4% | 0.732 |
| | office2pdf | 85 | 100% | 90.9% | 68.4% | 43.5% | 0.730 |
| 30 Vietnamese forms and reports, `.docx` and `.xlsx` | **topdf** | 30 | 96.7% | 95.8% | 90.6% | 86.7% | 0.801 |
| | office2pdf | 18 | 56.7% | 50.8% | 38.7% | 20.0% | 0.358 |
| the 18 of these 30 that both convert | **topdf** | 18 | 94.4% | 94.3% | 90.5% | 88.9% | 0.774 |
| | office2pdf | 18 | 94.4% | 84.6% | 64.5% | 33.3% | 0.597 |

On slides the two are equal. The 12 Vietnamese files that office2pdf refuses all stop with the same message ("Failed to parse float") and look like the work of one program, so they are one fault, not twelve.

`.doc`, `.xls`, `.ppt`, `.odt`, `.ods`, `.odp` and `.rtf` have tests, but no table like this yet.

## Time and memory

The 120 Word files above, a new process for each file, three at a time:

| | Time, middle | Time, worst | Memory, middle | Memory, worst |
| --- | --- | --- | --- | --- |
| **topdf** | 0.24 s | 1.1 s | 115 MB | 157 MB |
| office2pdf | 0.52 s | 3.7 s | **53 MB** | 351 MB |
| LibreOffice | 1.54 s | 2.8 s | 227 MB | 434 MB |

The very first file after installing takes topdf about a second longer. LibreOffice can also convert many files in one process, which is faster than this.

## Which one should I use?

| | topdf | office2pdf | LibreOffice |
| --- | --- | --- | --- |
| Reads | 10 kinds | `.docx`, `.xlsx`, `.pptx` | nearly everything |
| Written in | Go, with a Rust engine as WebAssembly | Rust | C++ |
| To install | one program, 20 MB | one program, 91 MB in our build | an office suite, hundreds of MB |
| Licence | Apache-2.0 | Apache-2.0 | MPL-2.0 |
| Choose it for | a Go program or a small server, mostly Word files | a Rust program, little memory | rare kinds of files, macros, editing |

If a PDF must be exactly what Office shows, only Office gives that.

## Measure it yourself

[compare.py](compare.py) made all the tables. Give it a folder with reference PDFs and one or more folders with PDFs of the same names:

```bash
python3 docs/compare.py -v from-word/ from-topdf/ from-libreoffice/
```

It needs Python with Pillow, and poppler-utils. `-v` lists the worst files first. Always look at the pages as well: a lost accent hardly moves these numbers.
