#!/usr/bin/env bash
# Run from examples/ after mkbench.sh 100. Use an idle machine.
# Override RUNS, BENCH_TIME, or PROFILE_SECONDS for shorter exploratory runs.
set -euo pipefail

out=${1:-../.amp/in/orb-backup/benchruntime}
mkdir -p "$out"
out=$(realpath "$out")
go version
go env GOOS GOARCH CGO_ENABLED
printf 'revision: %s\n' "$(git rev-parse HEAD)"
printf 'GOMAXPROCS: %s\n' "${GOMAXPROCS:-default}"

for variant in master fn; do
	go test -c -o "$out/$variant.test" "./bench_$variant/smoke"
	: >"$out/$variant.txt"
done

for (( run=0; run<${RUNS:-10}; run++ )); do
	# Alternate the order to avoid assigning time drift to one variant.
	variants=(master fn)
	if (( run % 2 )); then variants=(fn master); fi
	for variant in "${variants[@]}"; do
		"$out/$variant.test" -test.run='^$' -test.bench='^Benchmark(QueryAll|QueryWithEdges|CreateUpdate)$' \
			-test.benchmem -test.benchtime="${BENCH_TIME:-2s}" | tee -a "$out/$variant.txt"
	done
done

for benchmark in QueryAll QueryWithEdges CreateUpdate; do
	for variant in master fn; do
		# Use a fixed iteration count so the CPU profile doesn't include a
		# timed calibration ladder whose iterations are absent from the result.
		iterations=$(awk -v name="Benchmark$benchmark" -v seconds="${PROFILE_SECONDS:-8}" '
			$1 == name || index($1, name "-") == 1 { sum += $3; n++ }
			END { if (!n || sum <= 0) exit 1; print int(seconds * 1e9 * n / sum + 0.5) + 1 }' "$out/$variant.txt")
		"$out/$variant.test" -test.run='^$' -test.bench="^Benchmark$benchmark\$" \
			-test.benchmem -test.benchtime="${iterations}x" \
			-test.cpuprofile="$out/$variant-$benchmark.cpu" | tee "$out/$variant-$benchmark.txt"
	done
done

if command -v benchstat >/dev/null; then
	benchstat -ignore pkg "$out/master.txt" "$out/fn.txt"
fi
