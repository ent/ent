#!/usr/bin/env bash
# usage: bench1.sh <bench_master|bench_spike>
#
# Run from examples/ after mkbench.sh. Rebuilds the root generated package
# three times after a cache miss and prints the number of compiled functions.
# Dependencies stay cached: appending a comment changes only that package.
set -euo pipefail

dir=$1
go build "./$dir/ent/..." >/dev/null
for i in 1 2 3; do
	echo "// touch $RANDOM$i" >>"$dir/ent/client.go"
	/usr/bin/time -f "$dir: %es wall, %Us user, %MKB maxrss" go build "./$dir/ent" 2>&1 | tail -1
done
archive="$(mktemp)"
go build -o "$archive" "./$dir/ent"
go tool nm -size -type "$archive" 2>/dev/null | awk '$3=="T"||$3=="t"' >"$archive.nm"
echo "$dir: functions $(wc -l <"$archive.nm"), machine code bytes $(awk '{s+=$2} END {print s}' "$archive.nm"), shaped instantiations $(grep -c 'go.shape' "$archive.nm"), root package lines $(cat "$dir"/ent/*.go | wc -l)"
rm -f "$archive" "$archive.nm"
