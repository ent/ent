# Generic runtime spike

This branch is a spike. It shows what ent's generated code looks like when the builder bodies move into a shared runtime and the generated code keeps only structs, descriptors and one-line shells. It is evidence for a plan, not a change to merge.

The spike keeps the exported API of the generated packages. `examples/start/start.go` is unchanged and prints the same output.

## What to read

| Path | Content |
| --- | --- |
| `examples/start/ent/` | The generated code of the getting-started example, replaced by shells. Compare it with `master` to see the before and after. |
| `examples/start/ent/schema.go` | One descriptor per schema type and the edge bindings. |
| `examples/start/ent/user_query.go`, `user_create.go`, `user_update.go` | The shells that remain for one type. |
| `examples/start/ent/user/mutation.go` | Typed mutation accessors over field handles. |
| `entrt/` | The runtime. `node.go` holds descriptors and decoding, `query.go` queries and eager loading, `builder.go` create, update and delete, `mutation.go` mutation state. |
| `examples/start/check/` | A test of the paths that `start.go` does not cover: eager loading, hooks, interceptors, transactions, old values. |

## What is not real yet

- **The shells are not produced by entc.** `tools/genshells.py` writes them from a field and edge list in the script. It stands in for templates. `go generate ./...` in `examples` overwrites `examples/start/ent` with the code the current templates produce, so the `generate` CI job reports a diff if it runs on this branch.
- **The runtime is SQL only** and covers the features that `examples/start` and the benchmark schema use. There is no Gremlin, upsert, privacy, entql, edge schema, or custom ID type.
- **Two behaviours differ from `master`** and must not survive into a real implementation. Some error texts of the name-based mutation methods and of `OldX` changed. `withHooks` no longer copies the mutation that the hook chain returns into the builder.
- **The runtime is not optimised.** On in-memory SQLite it is 10% to 30% slower than the generated code.

## Measurements

Generated lines, counted by `tools/loc.py`:

| Project | `master` | Shells | Change |
| --- | --- | --- | --- |
| `examples/start` (3 schemas) | 9,459 | 3,977 | -58% |
| Synthetic (100 schemas, 8 fields and 4 edges each) | 506,661 | 215,015 | -58% |

Cache-miss rebuild of the root generated package of the synthetic project, on 8 cores with Go 1.26.0, three runs each:

| Variant | Wall | Peak memory | Functions | Machine code |
| --- | --- | --- | --- | --- |
| `master` | 29.6 s, 31.0 s, 32.3 s | 4.2 GiB | 63,988 | 19.2 MB |
| Shells | 20.6 s, 21.3 s, 22.2 s | 2.9 GiB | 65,788 | 8.9 MB |

Build time follows the number of compiled functions, and API compatibility fixes about 400 methods per schema type. Two rules keep the function count level with `master`:

1. A type parameter that stands for a node is a pointer type (`*User`), never the entity struct. Pointer type arguments share one compiled body.
2. The generator declares no generic type per schema type. Each typed setter is a plain one-line method.

## Go 1.27 generic methods

`entrt/spike/gm` explores a second step, which changes the API. Go 1.27 lets a method declare its own type parameters. One `Set` method then takes a typed field handle and a value of the field's type, and one `With` method takes a typed edge handle. The generated code needs no builder types and no method per field or edge. It keeps the entity structs, the descriptors and one struct of handles per type.

```go
u, err := client.User.Create().Set(Users.Age, 30).Set(Users.Name, "a8m").Save(ctx)

groups, err := client.Group.Query().
	Where(Groups.Name.EQ("GitHub")).
	With(Groups.Users, func(q *gm.Query[*User, int]) { q.With(Users.Cars) }).
	All(ctx)
```

| Path | Content |
| --- | --- |
| `entrt/spike/gm/gm.go` | The typed layer: handles, a generic client and generic builders over `entrt`. About 300 lines. |
| `examples/startgm/ent/ent.go` | Everything a generator would emit for the schema of `examples/start`. Written by hand. |
| `examples/startgm/start_test.go` | The flow of `start.go` on this API. |

These files have a `go1.27` build constraint. Go 1.26 skips them.

The same synthetic project, all three variants built with Go 1.27.4 on 8 cores:

| Variant | Generated lines | Root package rebuild | Functions | Machine code |
| --- | --- | --- | --- | --- |
| `master` | 506,661 | 31.7 s | 63,979 | 19.6 MB |
| Shells | 215,015 | 21.6 s | 65,782 | 9.0 MB |
| Handles and generic methods | 43,981 | 12.2 s | 41,693 | 6.3 MB |

The handle variant has 91% fewer generated lines than `master`, but only 35% fewer compiled functions. The root package has 14,391 lines and still compiles 41,693 functions. Each schema type instantiates the generic client, query, create, update, delete and mutation types, and the compiler emits a wrapper for every method of every instantiated type. A fluent builder that returns typed results needs a generic type per schema type, so this cost stays while the API is fluent.

Not measured: the compile time of a package that calls this API for many types.

## Reproduce

Run from `examples/`. The benchmark project is written to `examples/bench_master` and `examples/bench_spike`, which Git ignores.

```sh
go run ./start
go test ./start/check
../entrt/spike/tools/mkbench.sh 100
../entrt/spike/tools/bench1.sh bench_master
../entrt/spike/tools/bench1.sh bench_spike
python3 ../entrt/spike/tools/loc.py bench_master/ent bench_spike/ent
go test ./bench_master/smoke ./bench_spike/smoke -run '^$' -bench . -count 3
```

With Go 1.27, `mkbench.sh` also writes `examples/bench_gm`:

```sh
go test ./startgm/
../entrt/spike/tools/bench1.sh bench_gm
python3 ../entrt/spike/tools/loc.py bench_master/ent bench_gm/ent
go test ./bench_gm/smoke
```

`apidump` prints the exported API of the packages it is given, including promoted methods and fields. Run it from the repository root, once per variant, and compare the two outputs:

```sh
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_master 'entgo.io/ent/examples/bench_master/ent/...'
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_spike 'entgo.io/ent/examples/bench_spike/ent/...'
```

Both outputs have 63,964 entries. They differ only in six types that became aliases of runtime types: the five error types and `AggregateFunc`.
