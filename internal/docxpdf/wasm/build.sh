#!/bin/sh
# Builds ../docxide.wasm.gz and LICENSES.txt from docxide-pdf with docxide.patch
# and roxmltree with roxmltree.patch.
# Only needed after a change here: both files are kept in Git. Needs Rust with the
# target wasm32-unknown-unknown, curl, patch and python3.
set -eu
cd "$(dirname "$0")"
export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$HOME/.cache/opencapt-wasm}" LC_ALL=C
target=wasm32-unknown-unknown
mkdir -p "$CARGO_TARGET_DIR" _scratch
# get NAME-VERSION SHA256: unpacks a crate with the changes of its patch.
get() {
	file="$CARGO_TARGET_DIR/$1.crate"
	[ -f "$file" ] || curl -sSfL "https://static.crates.io/crates/${1%-*}/$1.crate" -o "$file"
	echo "$2  $file" | sha256sum -c --quiet
	rm -rf "_scratch/$1"
	tar -xzf "$file" -C _scratch
	patch -s -p1 -d "_scratch/$1" <"${1%%-*}.patch"
}
get docxide-pdf-0.23.3 fa7196d37fb217cf513fda7b9548e7e93effdca36bc2779c7eb80849dac8d840
get roxmltree-0.21.3 4a9cd7b33b8883867a277a43930e18c9ba8a6e0c4950fddc95e4bab50609787a

# No folder names of this computer in the result.
export CARGO_ENCODED_RUSTFLAGS="$(printf '%s\037' --cfg 'getrandom_backend="custom"' \
	--remap-path-prefix="${CARGO_HOME:-$HOME/.cargo}=/cargo")--remap-path-prefix=$PWD=/src"
cargo build --release --locked --target $target
python3 -I guard.py "$CARGO_TARGET_DIR/$target/release/docxide_host.wasm" "$CARGO_TARGET_DIR/guarded.wasm"
gzip -9nc "$CARGO_TARGET_DIR/guarded.wasm" >../docxide.wasm.gz
cargo metadata --format-version 1 --locked --filter-platform $target | python3 -I licenses.py >LICENSES.txt
