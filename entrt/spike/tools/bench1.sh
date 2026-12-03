#!/usr/bin/env bash
# usage: bench1.sh <benchmark directory> [package relative to it, default ent]
# Set NM_OUTPUT to keep the last text symbol list for analysis.
#
# Run from examples/ after mkbench.sh. Rebuilds the root generated package
# three times after a cache miss and prints the number of compiled functions.
# Dependencies stay cached: appending a comment changes only that package.
set -euo pipefail

pkg="$1/${2:-ent}"
scratch=../.amp/in/orb-backup
mkdir -p "$scratch"
archive="$(mktemp "$scratch/bench1.XXXXXXXX")"
source="$(find "$pkg" -maxdepth 1 -name '*.go' -print -quit)"
size="$(wc -c < "$source")"
cleanup() {
	truncate -s "$size" "$source"
	rm -f "$archive" "$archive.nm"
}
trap cleanup EXIT
go build "./$pkg"
for i in 1 2 3; do
	truncate -s "$size" "$source"
	echo "// cache miss $(date +%s%N)" >>"$source"
	/usr/bin/time -f "$pkg run $i: %es wall, %Us user, %MKB maxrss" go build -o "$archive" "./$pkg"
	go tool nm -size -type "$archive" 2>/dev/null | awk '$3=="T"||$3=="t"' >"$archive.nm"
	awk -v label="$pkg run $i" '/go\.shape/ {shaped++} {bytes+=$2} END {printf "%s: functions %d, machine code bytes %.0f, shaped symbols %d\n", label, NR, bytes, shaped}' "$archive.nm"
done
if [[ -n "${NM_OUTPUT:-}" ]]; then
	cp "$archive.nm" "$NM_OUTPUT"
fi
