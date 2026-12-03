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

stock_import_object_bytes=0
for variant in "${variants[@]}"; do
	mkdir -p "$variant/importer"
	printf 'package importer\nimport _ "entgo.io/ent/examples/%s/ent"\n' "$variant" > "$variant/importer/import.go"
	archive=$(go list -export -f '{{.Export}}' "./$variant/importer")
	bytes=$(stat -c %s "$archive")
	object_bytes=$(go tool pack p "$archive" _go_.o | wc -c)
	go tool nm -size "$archive" > "$work/$variant-importer.nm"
	text=$(awk '$3 ~ /^[Tt]$/ { n++ } END { print n+0 }' "$work/$variant-importer.nm")
	printf '%s blank importer: %s archive bytes, %s object bytes, %s text symbols\n' "$variant" "$bytes" "$object_bytes" "$text"
	if [[ $variant == bench_direct_stock ]]; then
		stock_import_object_bytes=$object_bytes
	fi
	# Export metadata lists transitive imports, including the opt-in runtime.
	# Compare objects so those dependency names do not count as emitted code.
	[[ $text == 0 && $object_bytes -le $stock_import_object_bytes ]]
done

stock_caller_bytes=0
for variant in "${variants[@]}"; do
	python3 "$tools/gencaller.py" "$variant" 100 --split
	gofmt -w "$variant/caller" "$variant/callers" "$variant/link"
	# A blank import does not force method instantiation. One fluent caller
	# catches accidental instantiation for all 100 schemas without linking.
	archive=$(go list -export -f '{{.Export}}' "./$variant/callers/t000")
	bytes=$(stat -c %s "$archive")
	go tool nm -size "$archive" > "$work/$variant-single-caller.nm"
	text=$(awk '$3 ~ /^[Tt]$/ { n++ } END { print n+0 }' "$work/$variant-single-caller.nm")
	printf '%s single-schema caller: %s archive bytes, %s text symbols\n' "$variant" "$bytes" "$text"
	if [[ $variant == bench_direct_stock ]]; then
		stock_caller_bytes=$bytes
	fi
	[[ $bytes -le $stock_caller_bytes ]]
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
