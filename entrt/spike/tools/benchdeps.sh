#!/usr/bin/env bash
# Run from examples/: benchdeps.sh bench_fn
# The caller imports every handle package, if present. Change a harmless
# exported constant so downstream packages see a new root export hash.
set -euo pipefail
variant=$1
source="$variant/ent/zz_bench_cache_miss.go"
if [[ -e "$source" ]]; then
	echo "refusing to overwrite $source" >&2
	exit 1
fi
trap 'rm -f "$source"' EXIT
for i in 0 1 2 3; do
	printf 'package ent\n\nconst BenchmarkCacheMiss = %s\n' "$(date +%s%N)" >"$source"
	if [[ "$i" == 0 ]]; then
		go build "./$variant/caller"
	else
		/usr/bin/time -f "$variant dependency build $i: %es wall, %Us user, %MKB maxrss" go build "./$variant/caller"
	fi
done
