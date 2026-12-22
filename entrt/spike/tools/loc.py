#!/usr/bin/env python3
"""usage: loc.py <master ent dir> <spike ent dir>: generated lines per file class."""
import os, re, sys, collections
def classify(p):
    parts = p.split('/'); f = parts[-1]
    if len(parts) == 1:
        m = re.search(r'_(create|update|delete|query)\.go$', f)
        if m: return '<type>_' + m.group(1) + '.go'
        if f in ('client.go', 'ent.go', 'tx.go', 'mutation.go', 'runtime.go', 'generate.go', 'schema.go'): return f
        return '<type>.go (model)'
    if parts[0] == 'schema' or not f.endswith('.go'): return None
    if f in ('where.go', 'mutation.go'): return '<type>/' + f
    if parts[0] in ('hook', 'migrate', 'predicate', 'enttest', 'runtime', 'smoke'): return 'other packages'
    return '<type>/<type>.go (meta)'
def count(root):
    tot = collections.Counter(); code = collections.Counter()
    for d, _, fs in os.walk(root):
        for f in fs:
            p = os.path.relpath(os.path.join(d, f), root)
            if not f.endswith('.go'): continue
            k = classify(p)
            if k is None: continue
            lines = open(os.path.join(d, f)).read().split('\n')
            tot[k] += len(lines) - 1
            code[k] += sum(1 for l in lines if l.strip() and not l.strip().startswith('//'))
    return tot, code
bt, bc = count(sys.argv[1]); st, sc = count(sys.argv[2])
for k in ('runtime.go', 'generate.go', 'tx.go'):
    for c in (bt, bc, st, sc): c['other packages'] += c.pop(k, 0)
keys = sorted(set(bt) | set(st), key=lambda k: -bt.get(k, 0))
print(f"{'file class':26} {'master':>8} {'spike':>8} {'change':>7}")
for k in keys:
    b, s = bt.get(k, 0), st.get(k, 0)
    print(f"{k:26} {b:8d} {s:8d} {((s-b)*100/b if b else 0):+6.0f}%")
B, S = sum(bt.values()), sum(st.values()); BC, SC = sum(bc.values()), sum(sc.values())
print(f"{'TOTAL lines':26} {B:8d} {S:8d} {(S-B)*100/B:+6.0f}%")
print(f"{'TOTAL non-comment lines':26} {BC:8d} {SC:8d} {(SC-BC)*100/BC:+6.0f}%")
