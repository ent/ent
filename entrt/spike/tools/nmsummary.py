#!/usr/bin/env python3
"""Group the T/t symbols saved by bench1.sh, without deduplicating names."""
import re
import sys
from collections import defaultdict


def kind(symbol):
    root = "entgo.io/ent/entrt."
    api = "entgo.io/ent/entrt/spike/"
    method = re.match(r"(entgo\.io/ent/entrt(?:/spike/(?:gm|fn))?\.)(?:\(\*)?(\w+)\[", symbol)
    if method:
        pkg, name = method.groups()
        if pkg == api + "gm." and name in ("Field", "Edge"):
            return f"Fluent {name.lower()} methods"
        if name == "Query":
            return "Query builder methods"
        if name in ("Mutation", "NodeMutation"):
            return "Mutation methods"
        if name in ("Create", "Update", "UpdateOne", "Delete"):
            return "Write builder methods"
        if name in ("Client", "Schema"):
            return "Per-schema client and schema methods"
    if symbol.startswith(api):
        return "API package functions and closures"
    if symbol.startswith(root):
        if re.match(r"(F|FN|One|Many|Default|Validator)\[", symbol[len(root):]):
            return "Runtime field and edge descriptor helpers"
        return "Other runtime helpers and wrappers"
    if symbol.startswith("entgo.io/ent/dialect/sql."):
        return "SQL helpers and closures"
    if re.match(r"entgo\.io/ent/examples/bench_(gm|fn)/ent\.", symbol):
        return "Generated package functions and closures"
    return "Compiler and other imported symbols"


def summarize(path):
    stats = defaultdict(lambda: [0, 0, 0])
    with open(path) as symbols:
        for line in symbols:
            _, size, _, symbol = line.strip().split(maxsplit=3)
            row = stats[kind(symbol)]
            row[0] += 1
            row[1] += int(size)
            row[2] += "go.shape" in symbol
    stats["Total"] = [sum(col) for col in zip(*stats.values())]
    return stats


gm, fn = map(summarize, sys.argv[1:])
print("| Symbol group | Fluent functions | Fluent bytes | Fluent shaped | Function API functions | Function API bytes | Function API shaped |")
print("| --- | ---: | ---: | ---: | ---: | ---: | ---: |")
for name in sorted((gm.keys() | fn.keys()) - {"Total"}) + ["Total"]:
    print(f"| {name} | " + " | ".join(f"{n:,}" for n in gm[name] + fn[name]) + " |")
