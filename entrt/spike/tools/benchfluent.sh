#!/usr/bin/env bash
# Compare stock and direct fluent SQL query generation on the 100-schema fixture.
# Run with the same Go toolchain and GOMAXPROCS for both outputs.
set -euo pipefail

tools="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$tools/../../../examples"
scratch="$PWD/../.amp/in/orb-backup"
mkdir -p "$scratch"
work=$(mktemp -d "$scratch/benchfluent.XXXXXXXX")
variants=(bench_direct_stock bench_direct_query)
schema=./bench_direct_stock/ent/schema
python3 "$tools/mkschema.py" "$schema" 100
go build -buildvcs=false -o "$work/genfluent" entgo.io/ent/entrt/spike/tools/genfluent

generate() {
	local variant=$1 target=$2 run=${3:-}
	local flags=()
	if [[ $variant == bench_direct_query ]]; then
		flags=(-generic-builders)
	fi
	local timer=()
	if [[ -n $run ]]; then
		timer=(/usr/bin/time -f "$variant generation $run: %es wall, %Us user, %MKB maxrss")
	fi
	"${timer[@]}" "$work/genfluent" "${flags[@]}" -target "$target" -package "entgo.io/ent/examples/$variant/ent" "$schema"
}

for variant in "${variants[@]}"; do
	generate "$variant" "./$variant/ent"
done
for run in 1 2 3; do
	for variant in "${variants[@]}"; do
		generate "$variant" "$work/$variant-$run/ent" "$run"
	done
done
python3 "$tools/loc.py" "${variants[0]}/ent" "${variants[1]}/ent"

for variant in "${variants[@]}"; do
	python3 "$tools/gencaller.py" "$variant" 100 --split
	gofmt -w "$variant/caller" "$variant/callers" "$variant/link"
	for pkg in ent caller; do
		NM_OUTPUT="$work/$variant-$pkg.nm" bash "$tools/bench1.sh" "$variant" "$pkg"
	done
	go build -buildvcs=false -o "$work/$variant" "./$variant/link"
	printf '%s linked: %s bytes\n' "$variant" "$(stat -c %s "$work/$variant")"
	"$work/$variant"
	go build "./$variant/callers/..."
	archive=$(go list -export -f '{{.Export}}' "./$variant/ent")
	printf '%s root PKGDEF: %s bytes (archive: %s bytes)\n' "$variant" \
		"$(go tool pack p "$archive" __.PKGDEF | wc -c)" "$(stat -c %s "$archive")"
done

for mode in many one; do
	for run in 1 2 3; do
		for variant in "${variants[@]}"; do
			(
				if [[ $mode == many ]]; then
					source="$variant/ent/ent.go"
					pkg="./$variant/callers/..."
					epoch=EntSpikeBenchEpoch
					expected_root=1 expected_callers=100
				else
					source="$variant/callers/t000/caller.go"
					pkg="./$variant/callers/t000"
					epoch=entSpikeBenchEpoch
					expected_root=0 expected_callers=1
				fi
				size=$(wc -c < "$source")
				trap 'truncate -s "$size" "$source"' EXIT
				# Change export data for root invalidation, rather than relying on
				# a source comment to change the archive's content hash.
				printf '\nconst %s = %s\n' "$epoch" "$(date +%s%N)" >> "$source"
				log="$work/$variant-$mode-$run.trace"
				/usr/bin/time -f "$variant $mode $run: %es wall, %Us user, %MKB maxrss" \
					-o "$log.time" go build -x "$pkg" > "$log" 2>&1 || { tail -40 "$log" >&2; exit 1; }
				cat "$log.time"
				root="entgo.io/ent/examples/$variant"
				root_count=$(grep -Fc " -p $root/ent " "$log" || :)
				caller_count=$(grep -Fc " -p $root/callers/" "$log" || :)
				printf '%s %s %s: compiled %s root, %s caller packages\n' "$variant" "$mode" "$run" "$root_count" "$caller_count"
				[[ $root_count == "$expected_root" && $caller_count == "$expected_callers" ]]
			)
		done
	done
done
printf 'Archives and build traces: %s\n' "$work"
