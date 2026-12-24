# Changes

## Not released

- `topdf -d FOLDER FILE...` converts many files at once.
- `topdf serve` converts over HTTP, with a small upload page.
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
