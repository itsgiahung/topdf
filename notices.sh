#!/bin/sh
# Collects the licences of everything compiled into the programs under ./cmd.
# Usage, in the folder of a go.mod: sh notices.sh NAME > THIRD_PARTY_LICENSES.txt
export LC_ALL=C # the same order on every computer
set -eu
echo "$1 contains the following software and fonts."
list='{{with .Module}}{{.Path}} {{if .Main}}(main){{else if not .Replace}}{{.Version}}{{end}}	{{.Dir}}{{end}}'
{ go list -deps -f "$list" ./cmd/...
  GOOS=windows go list -deps -f "$list" ./cmd/...; } |
	sort -u | while IFS='	' read -r name dir; do
	name=${name% }
	case "$name" in
	"") continue ;;
	*"(main)") [ -d "$dir/internal/docxpdf" ] || continue ;; # topdf holds code of others, OpenCAPT does not
	esac
	find "$dir" -maxdepth 4 -type f ! -path '*/testdata/*' \( -iname 'LICENSE*' -o -iname 'NOTICE*' -o -iname 'COPYING*' \) ! -name '*.sh' ! -name '*.py' | sort | while read -r file; do
		printf '\n==== %s: %s\n\n' "${name% (main)}" "${file#"$dir"/}"
		cat "$file"
	done
done
printf '\n==== Go standard library %s: LICENSE\n\n' "$(go env GOVERSION)"
cat "$(go env GOROOT)/LICENSE" 2>/dev/null || cat /usr/share/licenses/golang/LICENSE
