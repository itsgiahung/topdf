# How good is it?

Unless a section says otherwise, measured on 23 December 2026 with office2pdf 0.12.1 and LibreOffice 26.8.3, on one Linux desktop with the same fonts for all. Each program ran with its default settings.

What the columns mean:

- **Pages:** files with as many pages as the reference.
- **Words:** words of the reference that are in the PDF.
- **Place:** words that stand on the same page, within 6 points (2 mm) of the same place.
- **95%:** files with at least 95% of their words in place.
- **Look:** likeness of the first 5 pages as pictures, from 0 to 1.

Left out: 1 Word file whose reference PDF is damaged, and 17 sheets and slides for which we have no LibreOffice PDF.

Words, place and look are means over the files; a file that was not converted counts as 0.

## Against Microsoft Office 16

Measured on 25 December 2026. The files are those under `tests/fixtures` of [office2pdf](https://github.com/developer0hye/office2pdf); Word, Excel and PowerPoint 16.0.19127 on Windows made the reference PDFs.

| Files | | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- | --- |
| 180 `.docx` | **topdf** | 98.9% | 97.2% | 88.0% | 78.3% | 0.816 |
| | LibreOffice | 96.7% | 96.0% | 75.1% | 62.2% | 0.698 |
| 99 `.pptx` | **topdf** | 100% | 97.3% | 84.8% | 60.6% | 0.797 |
| | LibreOffice | 100% | 96.8% | 82.5% | 60.6% | 0.799 |
| 125 `.xlsx` | **topdf** | 92.0% | | | | |
| | LibreOffice | 89.6% | | | | |
| the 122 `.xlsx` of up to 50 pages | **topdf** | 94.3% | 92.5% | 52.0% | 27.9% | 0.474 |
| | LibreOffice | 91.8% | 89.7% | 49.7% | 27.9% | 0.457 |

- **Not a neutral test:** topdf was changed to match these PDFs, so expect less on files it has never seen. Many files are there twice, under two names.
- Left out: files made to crash a program, files that Office did not open, and 2 sheets of which Office made an empty PDF.
- Excel uses the paper and the screen of its computer. This one had Letter paper, so both programs were given the sheets with Letter written in where they name no size. Its screen was set to 150%, which makes rows a little lower and columns a little wider than at 100%; topdf follows 100%. Most of the ten sheets with another number of pages, and most of the low "place" of sheets, come from that.
- office2pdf was not run in this test.
- Still different: text on one line with a text box is hidden behind it, box and whisker charts, shadows of text, the cloud and some other shapes of old Word drawings, tables of contents that Word fills in while printing, and icons of attached files.

## Files from the web, against PDFs made by Office

The fairest test here: files that topdf had not been developed with, each with a PDF that Word, Excel or PowerPoint wrote (the PDF says so itself). Most come from reports in LibreOffice's public bug tracker, listed in [samples-web.tsv](samples-web.tsv), so they are harder than everyday files, above all for LibreOffice. The rest lay beside their PDF in public GitHub repositories. Pairs of which no program finds half of the words were left out (`compare.py -f`): there the PDF belongs to another version of the file.

| Files | | Converted | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 70 `.docx` | **topdf** | 69 | 87.1% | 92.4% | 69.7% | 48.6% | 0.663 |
| | LibreOffice | 69 | 75.7% | 88.3% | 55.2% | 24.3% | 0.542 |
| | office2pdf | 68 | 67.1% | 84.3% | 27.9% | 10.0% | 0.297 |
| 62 `.pptx` | **topdf** | 62 | 98.4% | 88.4% | 63.9% | 46.8% | 0.602 |
| | LibreOffice | 62 | 98.4% | 88.4% | 69.1% | 51.6% | 0.725 |
| | office2pdf | 62 | 98.4% | 89.8% | 65.2% | 48.4% | 0.621 |
| 22 `.doc` | **topdf** | 22 | 90.9% | 90.1% | 62.0% | 59.1% | 0.513 |
| | LibreOffice | 22 | 63.6% | 85.6% | 38.2% | 4.5% | 0.423 |
| 10 `.xlsx` | **topdf** | 10 | 90.0% | 77.8% | 51.7% | 30.0% | 0.387 |
| | LibreOffice | 10 | 80.0% | 88.6% | 45.3% | 30.0% | 0.298 |
| | office2pdf | 9 | 80.0% | 59.2% | 21.6% | 0.0% | 0.281 |
| 5 `.ppt` | **topdf** | 5 | 100% | 84.9% | 72.5% | 60.0% | 0.571 |
| | LibreOffice | 5 | 100% | 87.3% | 85.2% | 60.0% | 0.801 |
| 3 `.xls` | **topdf** | 3 | 0% | 64.2% | 13.6% | 0% | 0.265 |
| | LibreOffice | 3 | 33.3% | 79.9% | 34.5% | 0% | 0.281 |

- topdf is ahead with Word files and behind LibreOffice with slides. Of the sheets and old slides there are too few to say much.
- These files showed two faults that are now repaired, and the numbers are from after that: padding of single cells in `.doc`, and cells merged with `hMerge` in `.docx`. Before, "place" was 10.2% for `.doc` and 68.3% for `.docx`. 12 of the 22 `.doc` files come from one publisher and had the first fault, so that row flatters topdf.
- Still wrong in these files: right-to-left text in `.doc`, several line charts in `.xls`, handwriting (ink) in slides, some EMF drawings with far too thick lines. A Word file packed inside a Word file is refused when it has pictures or numbered lists of its own. Text does not wrap around SmartArt: the diagram stands before its paragraph. Pictures of files put into a sheet are drawn, but not a bitmap inside them, such as the icon of a PDF.

## Vietnamese exam papers, by eye

Ten papers of the school-leaving exam from the web, 138 pages: mathematics 2022 (four `.doc`, with solutions) and 2027 (two `.docx`), chemistry 2023 (one `.doc`, three `.docx`). They are full of MathType formulas, graphs and drawings. There is no PDF from Word to compare with, so every page was read by eye once, next to LibreOffice's where something looked odd. After the repairs the places of the faults were looked at again, not every page.

They showed faults that no score had shown, now repaired:

- MathType formulas lost nearly all their letters. Letters, tall brackets, arrows and hats over letters, and signs such as ∈ and ℝ now stand in place, without MathType's fonts.
- `.doc`: graphs and drawings made with Word's own tools were missing; so were symbols put in from Wingdings, columns of different widths, the space between paragraphs of different styles, and the indent that a numbered list sets.
- Text with a tab ran over a picture on its right.
- Hidden drawings were printed, and table rows with only hidden text left an empty grid.
- Circles in EMF drawings were missing.

Still wrong:

- Three of the five `.doc` papers come out one page shorter than the number of pages Word stored in the file (25 for 26, 23 for 24, 14 for 15); the other two match. Lines with formulas are a little lower than LibreOffice's; which of the two is right needs a PDF from Word.
- Tables with space between their cells are drawn with single lines.
- Two ornaments of Wingdings (0x96, 0x97) come out as small squares.

A `.docx` of 14 pages in English and Vietnamese, with lists and tables, has the same letters and the same page breaks as with LibreOffice.

These papers belong to others and are not in this repository.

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

For these files we have no PDFs from Office, so the numbers say how close a program is to LibreOffice, not to Office. LibreOffice has no row because it is the reference.

| Files | | Converted | Pages | Words | Place | 95% | Look |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 114 `.xlsx`, public test files | **topdf** | 114 | 87.7% | 85.9% | 69.2% | 56.1% | 0.635 |
| | office2pdf | 113 | 80.7% | 79.0% | 38.6% | 25.4% | 0.375 |
| 85 `.pptx`, public test files | **topdf** | 85 | 100% | 92.8% | 69.1% | 43.5% | 0.742 |
| | office2pdf | 85 | 100% | 90.9% | 68.4% | 43.5% | 0.730 |
| 30 Vietnamese forms and reports, `.docx` and `.xlsx` | **topdf** | 30 | 96.7% | 95.8% | 90.6% | 86.7% | 0.801 |
| | office2pdf | 18 | 56.7% | 50.8% | 38.7% | 20.0% | 0.358 |
| the 18 of these 30 that both convert | **topdf** | 18 | 94.4% | 94.3% | 90.5% | 88.9% | 0.774 |
| | office2pdf | 18 | 94.4% | 84.6% | 64.5% | 33.3% | 0.597 |

On slides the two are equal. The 12 Vietnamese files that office2pdf refuses all stop with the same message ("Failed to parse float") and look like the work of one program, so they are one fault, not twelve.

## office2pdf's own test files

The files another converter is developed against: every `.docx`, `.xlsx` and `.pptx` under `tests/fixtures` of [office2pdf](https://github.com/developer0hye/office2pdf) (many come from Apache POI's tests). The reference is LibreOffice. 429 files; 54 more are left out because LibreOffice makes no PDF of them.

| Files | | Converted | Pages | Words | Look |
| --- | --- | --- | --- | --- | --- |
| 185 `.docx` | **topdf** | 183 | 95.1% | 96.7% | 0.675 |
| | office2pdf | 181 | 93.0% | 95.3% | 0.605 |
| 139 `.xlsx` | **topdf** | 136 | 88.5% | 89.9% | 0.525 |
| | office2pdf | 135 | 80.6% | 86.9% | 0.318 |
| 105 `.pptx` | **topdf** | 105 | 100% | 97.2% | 0.742 |
| | office2pdf | 105 | 100% | 95.8% | 0.764 |

office2pdf draws these slides a little closer to LibreOffice. It also needs less memory (see below).

## OpenDocument files, against LibreOffice

Files from LibreOffice's own tests, 80 of each kind picked at random (78 `.odt` and 79 `.ods` had a LibreOffice PDF). OpenDocument is LibreOffice's own format, and many of these files hold a rare case on purpose. office2pdf does not read these kinds.

| Files | Converted | Pages | Words | Look |
| --- | --- | --- | --- | --- |
| 78 `.odt` | 77 | 94.9% | 89.7% | 0.575 |
| 79 `.ods` | 78 | 92.4% | 81.7% | 0.423 |
| 80 `.odp` | 80 | 100% | 88.0% | 0.557 |

`.ods` is the weakest of the three. `.rtf` has tests, but no table yet.

## Time and memory

The 120 Word files above, a new process for each file, three at a time:

| | Time, middle | Time, worst | Memory, middle | Memory, worst |
| --- | --- | --- | --- | --- |
| **topdf** | 0.24 s | 1.1 s | 115 MB | 157 MB |
| office2pdf | 0.52 s | 3.7 s | **53 MB** | 351 MB |
| LibreOffice | 1.54 s | 2.8 s | 227 MB | 434 MB |

The very first file after installing takes topdf one to two seconds longer. The times and memory in this table are those of v0.1.3; v0.1.4 reads installed fonts faster and needs less memory for the very first file. LibreOffice can also convert many files in one process, which is faster than this.

### At rest and at work

That is the memory of a program that starts, converts one file and ends: afterwards it uses nothing. A program that keeps running with the Go package inside, such as a server, looks like this (the three files of [samples](samples), one after the other):

| | Its own memory |
| --- | --- |
| Started, nothing converted yet | 1 MB |
| While it converts, highest | 57 to 63 MB |
| At rest after that | 48 to 50 MB |
| At rest after `debug.FreeOSMemory()` | 34 MB |

Add 6 to 17 MB of the program file that the system keeps in memory and can drop at any time. At rest it uses no processor time. What stays is the engine, ready for the next file: the first took 0.17 s, the later ones 0.01 to 0.02 s. A program that converts rarely can run the `topdf` program instead and keep nothing.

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
