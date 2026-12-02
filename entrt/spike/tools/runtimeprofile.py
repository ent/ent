#!/usr/bin/env python3
"""Summarize timed-workload stacks from benchruntime.sh CPU profiles."""
import argparse
import collections
from pathlib import Path
import re
import subprocess


def traces(binary, profile):
    out = subprocess.check_output(
        ["go", "tool", "pprof", "-traces", "-unit=ms", str(binary), str(profile)],
        text=True,
    )
    for chunk in re.split(r"^-+\+-+\s*$", out, flags=re.M)[1:]:
        lines = chunk.strip().splitlines()
        if not lines:
            continue
        amount, frame = lines[0].split(maxsplit=1)
        yield float(amount.removesuffix("ms")), tuple(
            s.strip().removesuffix(" (inline)") for s in (frame, *lines[1:])
        )


def summarize(directory, variant, benchmark, match):
    stem = directory / f"{variant}-{benchmark}"
    text = stem.with_suffix(".txt").read_text()
    iterations = int(re.search(rf"^Benchmark{benchmark}(?:-\d+)?\s+(\d+)", text, re.M)[1])
    total = foreground = driver = cgo = dbsql = setup = gc = 0.0
    binding = column_lookup = join = 0.0
    flat, cumulative = collections.Counter(), collections.Counter()
    for ms, frames in traces(directory / f"{variant}.test", stem.with_suffix(".cpu")):
        total += ms
        if any(f.endswith(".setup") for f in frames):
            setup += ms
            continue
        if not any(f.endswith(f".Benchmark{benchmark}") for f in frames):
            if any(f.startswith("runtime.gcBgMarkWorker") for f in frames):
                gc += ms
            continue
        foreground += ms
        in_cgo = any(f == "runtime.cgocall" for f in frames)
        in_driver = in_cgo or any("github.com/mattn/go-sqlite3." in f for f in frames)
        if in_driver:
            driver += ms
        if in_cgo:
            cgo += ms
        if not in_driver and any(f.startswith("database/sql.") for f in frames):
            dbsql += ms
        if any(f.endswith((".scanValues", ".assignValues")) for f in frames):
            binding += ms
            if "runtime.mapaccess2_faststr" in frames:
                column_lookup += ms
        if benchmark == "QueryWithEdges":
            # A descendant query is not part of its caller's join work.
            for f in frames:
                if f.endswith((".loadKids", ".loadParent", ".load")):
                    join += ms
                    break
                if f.endswith((".eagerRows", ".sqlAll", ".QueryNodes")) or ".queryRows[" in f:
                    break
        flat[frames[0]] += ms
        for f in set(frames):
            cumulative[f] += ms

    print(f"{variant} {benchmark}: {iterations} iterations; {total:.0f} ms sampled")
    print(f"  excluded: setup {setup:.0f} ms, background GC {gc:.0f} ms, "
          f"other {total - foreground - setup - gc:.0f} ms")
    for name, amount in (("foreground", foreground), ("SQLite driver and cgo", driver),
                         ("cgo only", cgo), ("non-driver foreground", foreground - driver),
                         ("database/sql outside driver", dbsql), ("row binding", binding),
                         ("column map lookup inside row binding", column_lookup),
                         ("eager join outside descendant queries", join)):
        print(f"  {name}: {1000 * amount / iterations:9.2f} us/op ({amount / foreground:6.2%})")
    print(f"  {'flat us/op':>10} {'cum us/op':>10} function")
    for f, value in cumulative.most_common():
        if match.search(f):
            print(f"  {1000 * flat[f] / iterations:10.2f} {1000 * value / iterations:10.2f} {f}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--match", default=r"cgocall|scanValues|assignValues|assignScanned|load|rowsOf|createSpec|updateSpec|NewMutation|ResetField|applyChange|mapaccess")
    args = parser.parse_args()
    for benchmark in ("QueryAll", "QueryWithEdges", "CreateUpdate"):
        for variant in ("master", "fn"):
            summarize(args.directory, variant, benchmark, re.compile(args.match))
