#!/usr/bin/env bash
# usage: mkbench.sh [N]
#
# Writes a synthetic project of N schemas (default 100; 8 fields and 4 edges
# each) under examples/: bench_master holds the code the current
# templates generate, bench_spike holds the same project with the root package
# and the per-type mutation files replaced by shells over entrt. It writes
# bench_fn from the schema graph, and bench_gm when Go 1.27 is available.
set -euo pipefail

n=${1:-100}
tools="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$tools/../../../examples"

rm -rf bench_master bench_spike
python3 "$tools/mkschema.py" bench_master/ent/schema "$n"
go run -mod=mod entgo.io/ent/cmd/ent generate ./bench_master/ent/schema
cp -r bench_master bench_spike
grep -rl examples/bench_master bench_spike | xargs sed -i 's#examples/bench_master#examples/bench_spike#g'
python3 "$tools/gen2.py" bench_spike/ent entgo.io/ent/examples/bench_spike/ent "$n"
# ent formats what it generates; the shell generator does not.
gofmt -w bench_spike/ent

for variant in bench_master bench_spike; do
	mkdir -p "$variant/smoke"
	for name in smoke_test bench_test; do
		sed "s#examples/bench_spike#examples/$variant#" "$tools/smoke/$name.go.tmpl" >"$variant/smoke/$name.go"
	done
	python3 "$tools/gencaller.py" "$variant" "$n"
	gofmt -w "$variant/caller" "$variant/link"
done
go build ./bench_master/... ./bench_spike/...

rm -rf bench_fn
mkdir -p bench_fn/schema bench_fn/smoke
cp bench_master/ent/schema/*.go bench_fn/schema/
go run -mod=mod entgo.io/ent/entrt/spike/tools/genfn -target ./bench_fn/ent -package entgo.io/ent/examples/bench_fn/ent ./bench_fn/schema
cp "$tools/smoke/bench_fn_test.go.tmpl" bench_fn/smoke/bench_test.go
python3 "$tools/gencaller.py" bench_fn "$n"
gofmt -w bench_fn/caller bench_fn/link
go build ./bench_fn/...

# The handle API of entrt/spike/gm calls generic methods, which need Go 1.27.
if [[ "$(go env GOVERSION)" < "go1.27" ]]; then
	echo "skipping bench_gm: $(go env GOVERSION) has no generic methods"
	exit 0
fi
rm -rf bench_gm
cp -r bench_spike bench_gm
rm -rf bench_gm/smoke
grep -rl examples/bench_spike bench_gm | xargs sed -i 's#examples/bench_spike#examples/bench_gm#g'
python3 "$tools/gengm.py" bench_gm/ent entgo.io/ent/examples/bench_gm/ent "$n"
gofmt -w bench_gm/ent
mkdir -p bench_gm/smoke
cp "$tools/smoke/smoke_gm_test.go.tmpl" bench_gm/smoke/smoke_test.go
python3 "$tools/gencaller.py" bench_gm "$n"
gofmt -w bench_gm/caller bench_gm/link
go build ./bench_gm/...
