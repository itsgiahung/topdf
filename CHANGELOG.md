# Changes

## v0.2.2 - 2026-12-25

- Word: a text box in the line of text takes its own room there, instead of covering the words beside it.
- Fonts that are missing are named, when no stand-in has the same letter widths: `topdf` writes them to standard error, `Options{MissingFont: ...}` in Go calls a function.

## v0.2.1 - 2026-12-25

- `topdf -skip-blank`, or `Options{SkipBlank: true}` in Go, leaves out the blank pages that Excel prints between others.

## v0.2.0 - 2026-12-25

- `topdf -d FOLDER FILE...` converts many files at once.
- `topdf serve` converts over HTTP, with a small upload page.
- `topdf -paper letter`, or `Options{Paper: Letter}` in Go, prints sheets that name no paper size on Letter. The default stays A4.
- Compared page by page with PDFs from Microsoft Office 16, and changed to match it:
  - Sheets: row heights; blank pages before the last page that holds something are printed, as Excel does; charts and shapes are cut at the edge of the page instead of running into the margin; bars of a chart keep the gap the file asks for.
  - Charts: axis steps, grey grid lines, the default title and series names, and scatter charts whose axes are stored the other way round.
  - Slides: shapes filled with the slide's own background, white headings of tables, text boxes that take their look from the presentation, and pictures of embedded objects from PowerPoint 2007.
  - Word: cell colours from table styles, page breaks between paragraphs, sizes written as "20pt", clip art drawn upside down, and a plain sans-serif font for files that name none.
- Workbooks locked only with Excel's built-in password open like any other.
- Parts written in UTF-16 or another declared encoding are read.
- Documentation: a guide, a Vietnamese README, examples for a server and for old Vietnamese text, and demo pictures made by `docs/demo/make.py`.

## v0.1.4 - 2026-12-23

- Custom shapes keep their arcs: rounded corners, circles and wedges are drawn again.
- A chart legend asked for at the top or left, drawn along the bottom, no longer overlaps the axis title.
- A line taller than the room left no longer runs off the paper: pages of tall pictures, one to a line, all print.
- `.doc` files with an impossible space before or after a paragraph no longer lose text or gain pages.
- About a fifth faster for one file at a time, mostly because installed fonts are no longer parsed whole. The very first file needs about 80 MB less memory and takes a second longer. The PDFs are the same.
- The `topdf` program has `--help` and `--version`.
- Ready-made programs with each release; more tests (90% of statements); new sample files.

## v0.1.3 - 2026-12-23

- Charts: category labels are turned as the file says, or when long ones would not fit, instead of being dropped; a bottom legend wider than its chart takes more rows; a long title goes on to more lines.

## v0.1.2 - 2026-12-23

- Page breaks are kept in sheets fitted to one page wide.
- Page numbers stand where `.doc` files put them, and `.doc` list items with automatic spacing close up.
- PowerPoint bullets without an indent no longer push lines off the slide.

## v0.1.1 - 2026-12-23

- Turned shapes and embedded objects in spreadsheets are drawn where they belong.
- Text is no longer lost beside a wrapped SmartArt diagram.
- Simple Word files packed inside Word files are read.

## v0.1.0 - 2026-12-23

First release as a repository of its own.
