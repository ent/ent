#!/usr/bin/env python3
"""Writes a synthetic ent schema of N types: 8 fields and 4 edges each."""
import sys, os
out, N = sys.argv[1], int(sys.argv[2])
os.makedirs(out, exist_ok=True)
names = [f"T{i:03d}" for i in range(N)]
for i, T in enumerate(names):
    kid, pal = names[(i + 1) % N], names[(i + 2) % N]
    parent, fan = names[(i - 1) % N], names[(i - 2) % N]
    open(os.path.join(out, T.lower() + ".go"), "w").write(f'''package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
)

type {T} struct{{ ent.Schema }}

func ({T}) Fields() []ent.Field {{
	return []ent.Field{{
		field.String("name").Default("unknown"),
		field.Int("age"),
		field.Float("score"),
		field.Bool("active"),
		field.Time("created_at"),
		field.String("city"),
		field.String("zip"),
		field.Int("rank"),
	}}
}}

func ({T}) Edges() []ent.Edge {{
	return []ent.Edge{{
		edge.To("kids", {kid}.Type).StorageKey(edge.Column("fk_parent")),
		edge.From("parent", {parent}.Type).Ref("kids").Unique(),
		edge.To("pals", {pal}.Type),
		edge.From("fans", {fan}.Type).Ref("pals"),
	}}
}}
''')
