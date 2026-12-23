# Contributing

## A file that comes out wrong

This helps most. Open an issue with the file (or a small one with the same fault) and a PDF or picture of how Office shows it. Remove names and private text first.

## Code

Only Go is needed. Before a pull request:

```bash
gofmt -l cmd internal *.go
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
```

- A fix comes with a small test that fails without it.
- No cgo, and a damaged file must never crash or hang the caller.
- Do not add GPL code; keep the notices of work taken from others (`NOTICE`).
- After adding a dependency: `sh notices.sh topdf > THIRD_PARTY_LICENSES.txt`.
- Do not commit documents that belong to other people.

Changing the Word engine (Rust, needs the `wasm32-unknown-unknown` target): run `internal/docxpdf/wasm/build.sh`, edit the sources under its `_scratch`, then `mkpatch.sh` and `build.sh` again. Run `mkpatch.sh` before `build.sh`, which unpacks the sources anew.

Changes come under the Apache-2.0 licence of the project.
