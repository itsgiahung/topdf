#!/bin/sh
# Writes docxide.patch from what was changed under _scratch since build.sh ran.
set -eu
cd "$(dirname "$0")"
crate=docxide-pdf-0.23.3
old=$(mktemp -d)
tar -xzf "${CARGO_TARGET_DIR:-$HOME/.cache/opencapt-wasm}/$crate.crate" -C "$old"
diff -rNq "$old/$crate/src" "_scratch/$crate/src" | sed 's/.* and _scratch.[^/]*.\(.*\) differ/\1/' | sort | while read -r f; do
	diff -uN --label "a/$f" --label "b/$f" "$old/$crate/$f" "_scratch/$crate/$f" || true
done >docxide.patch
rm -r "$old"
