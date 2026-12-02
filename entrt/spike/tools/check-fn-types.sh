#!/usr/bin/env bash
# Check each intentional compile error and reject unrelated build failures.
set -euo pipefail
tools="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$tools/../../../examples"
fixture=startfn/testdata/compile_rejections.go
if output=$(go build -gcflags='command-line-arguments=-e' "./$fixture" 2>&1); then
	echo 'invalid function API calls unexpectedly compiled' >&2
	exit 1
fi
expected=$(awk '/\/\/ want rejection/ {print NR}' "$fixture")
actual=$(printf '%s\n' "$output" | sed -nE "s#^$fixture:([0-9]+):[0-9]+: .*#\1#p" | sort -nu)
if [[ "$expected" != "$actual" ]]; then
	printf '%s\n' "$output" >&2
	exit 1
fi
printf 'Rejected %s invalid function API calls\n' "$(wc -l <<<"$actual")"
