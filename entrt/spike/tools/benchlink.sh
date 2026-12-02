#!/usr/bin/env bash
# Run from examples/ after mkbench.sh, with Go 1.27 or newer.
# Without arguments, measure all four variants. Pass benchmark directory names
# to select a subset.
set -euo pipefail

if (( $# == 0 )); then
	set -- bench_master bench_spike bench_gm bench_fn
fi

scratch=../.amp/in/orb-backup
mkdir -p "$scratch"
out=$(mktemp -d "$scratch/benchlink.XXXXXXXX")
trap 'rm -rf "$out"' EXIT

printf 'variant\tbuild\tfile_bytes\n'
for variant; do
	root=$(go list -f '{{.ImportPath}}' "./$variant/ent")
	caller=$(go list -f '{{.ImportPath}}' "./$variant/caller")
	mapfile -t uses < <(sed -nE 's/^func (UseT[0-9]+)\(.*/\1/p' "$variant/caller/caller.go")
	if (( ${#uses[@]} == 0 )); then
		echo "no UseT functions found in $variant/caller/caller.go" >&2
		exit 1
	fi
	{
		printf 'package main\n\nimport "%s"\n\nvar sink = []any{\n' "$caller"
		printf '\tcaller.%s,\n' "${uses[@]}"
		printf '}\n\nfunc main() { println(len(sink)) }\n'
	} >"$out/main.go"

	for build in default no-dwarf stripped no-inline no-inline-stripped; do
		flags=()
		case $build in
			no-dwarf) flags=(-ldflags=-w) ;;
			stripped) flags=('-ldflags=-s -w') ;;
			no-inline) flags=(-gcflags=all=-l) ;;
			no-inline-stripped) flags=(-gcflags=all=-l '-ldflags=-s -w') ;;
		esac
		go build "${flags[@]}" -o "$out/bin" "$out/main.go"
		printf '%s\t%s\t%s\n' "$variant" "$build" "$(stat -c %s "$out/bin")"
		if [[ $build == default ]]; then
			go tool nm -size "$out/bin" >"$out/linked.nm"
		fi
	done

	go build -o "$out/root.a" "./$variant/ent"
	go tool nm -size "$out/root.a" >"$out/root.nm"
	for stage in root linked; do
		awk -v label="$variant $stage" -v root="$root" -v caller="$caller" \
			-v stage="$stage" -v expected="${#uses[@]}" '
			$3 == "T" || $3 == "t" {
				name = $0
				sub(/^[[:space:]]*[^[:space:]]+[[:space:]]+[0-9]+[[:space:]]+[Tt][[:space:]]+/, "", name)
				if (index(name, caller ".UseT") == 1) uses++
				if (stage == "root" || index(name, root)) {
					n++; bytes += $2
				}
				if (index(name, root ".") == 1) {
					owned++; ownedBytes += $2
				}
				if (index(name, root ".(*T000") == 1) methods++
			}
			END {
				printf "%s: text symbols %d, text bytes %.0f\n", label, n, bytes
				printf "%s: root-prefixed symbols %d, root-prefixed bytes %.0f, T000 method symbols %d\n", label, owned, ownedBytes, methods
				if (stage == "linked" && uses != expected) {
					printf "expected %d linked caller functions; got %d\n", expected, uses > "/dev/stderr"
					exit 1
				}
			}' "$out/$stage.nm"
	done
done
