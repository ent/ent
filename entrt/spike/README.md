# Generic runtime spike

This branch is a spike. It compares three ways to move builder bodies into a shared runtime: one-line shells, fluent generic builders and non-fluent generic functions. It is evidence for a plan, not a change to merge.

The shell variant keeps the exported API of the generated packages. `examples/start/start.go` is unchanged and prints the same output.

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

The handle variant has 91% fewer generated lines than `master`, but only 35% fewer compiled functions. The symbol breakdown under [Non-fluent function API](#non-fluent-function-api) attributes the remaining functions to builder and mutation methods, field and edge handle methods, and other declarations.

## Non-fluent function API

[`entrt/spike/fn`](fn/fn.go) uses generic functions and one fixed instantiation of each `entrt` builder it uses. The generated package has no per-schema client, query builder or mutation type. It retains methodless typed schema, field and edge handles. A query source carries its result type and a pointer to the shared query state. It supports traversal without exposing fluent builder methods.

```go
u, err := fn.Create(ctx, c, Users.Schema, fn.Set(Users.Age, 30), fn.Set(Users.Name, "a8m"))
groups, err := fn.All(ctx, fn.From(c, Groups.Schema,
    fn.Where(fn.EQ(Groups.Name, "GitHub")),
    fn.With(Groups.Users, fn.With(Users.Cars)),
))
```

The field value and node types are checked at the call site. Query options carry the source node type, and nested eager-load options carry the edge's target node type. Hooks get `*fn.Mutation` directly and read typed values with `fn.Get`. This API does not require generic methods and builds with Go 1.26.

| Path | Content |
| --- | --- |
| [`fn/fn.go`](fn/fn.go) | The functions, typed handles and options, and adapters to `entrt`. |
| [`examples/startfn/ent`](../../examples/startfn/ent) | The model declarations and typed handles for the getting-started schema. |
| [`examples/startfn/start_test.go`](../../examples/startfn/start_test.go) | The SQLite flow, including hooks, nested eager loading and traversal. |
| [`tools/genfn.py`](tools/genfn.py) and [`tools/gencaller.py`](tools/gencaller.py) | The declaration generator and matched caller workloads. |

The measured Python pipeline converts the fluent spike's declarations and uses integer entity IDs. The function API is SQL-only. It does not provide the full fluent API or expose typed interceptor results. The measurements below do not include runtime throughput, query latency, linked binary size, or a clean build of all packages.

### Direct generation prototype

[`tools/genfn`](tools/genfn) loads the Go schema into an entc graph once. It generates models, typed handles and a minimal SQL client from that graph, and uses the existing entc templates for migration, schema metadata, defaults and validators. It does not generate or rewrite the fluent API. The Python generator remains in place for the existing benchmark pipeline.

From `examples/`, generate into a fresh output directory:

```sh
go run entgo.io/ent/entrt/spike/tools/genfn \
  -target ./bench_fn/direct/ent \
  -package entgo.io/ent/examples/bench_fn/direct/ent \
  ./start/ent/schema
go build ./bench_fn/direct/ent/...
```

The direct generator supports implicit integer IDs and `github.com/google/uuid.UUID` IDs. On create, a UUID ID comes from `fn.Set(Projects.ID, id)` or from the schema's default function. An explicit ID takes precedence over the default. Use `fn.EQ(Projects.ID, id)` for a typed lookup. Integer and UUID nodes can link to each other through edges. The generator does not support composite IDs, non-ID UUID fields, explicit edge fields, or schema middleware. The generated client does not include transactions. The tests use synthetic schemas, and the generation measurements below use integer IDs.

On the 100-schema workload, generation took 1.74, 1.46 and 1.39 s with `genfn`, compared with 5.13, 5.28 and 5.40 s for `ent generate`, `gen2.py`, `gengm.py` and `genfn.py` with their formatting and copy steps. Both pipelines started with fresh copies of the same schemas, used prebuilt generator binaries on Go 1.27.4 with `GOMAXPROCS=8`, and ran after one warm-up. The timings include schema loading, emission and formatting, not compilation of the emitted Go. The direct output had 44,636 lines compared with 42,940 from the rewrite pipeline; the outputs differ in layout and client surface.

`go tool nm -size -type` found 7,690 text symbols in the direct root archive and 6,973 in the rewritten root archive. The direct archive emitted 700 more closure symbols under `entrt.Many` and `entrt.One`; it did not emit more bodies for those functions. The matched caller archives both had 5,220 text symbols and 1,142,526 text bytes. Generated-package rebuild time was not measured for the direct output.

[Buf's plugin protocol](https://buf.build/blog/missing-guide-to-protobuf-plugins) gives each emitter compiled descriptors, not another emitter's source. This prototype uses the same separation in-process with `*gen.Graph`. Buf can also run independent plugin invocations concurrently. This prototype retains entc's existing parallel formatting and does not add concurrency, a plugin protocol, or a graph cache.

### Generated size and package rebuilds

All four variants use the same synthetic project: 100 schemas, with eight fields and four edges per schema. The measurements use Go 1.27.4 on the same Linux amd64 orb with `GOMAXPROCS=8`. The `master` row uses the unchanged entc templates from `master`. The line counts exclude schema inputs and caller packages. They were taken before adding the temporary cache-miss comments.

| Variant | Generated lines | Non-comment lines |
| --- | ---: | ---: |
| `master` | 506,658 | 397,930 |
| Shells | 215,011 | 131,145 |
| Fluent handles | 43,973 | 31,495 |
| Function API | 42,940 | 30,882 |

The timed builds warm the dependencies first and invalidate only the measured package. Each triple lists runs in order. `bench1.sh` counts every text symbol (`T` or `t`) and sums its size in the package archive. Counts and bytes were identical across all three runs of each package. This measures compiled code before linking, including compiler-generated wrappers and inlined closures emitted into the archive.

| Root generated package | Wall (s) | User CPU (s) | Peak RSS (KiB) | Functions | Machine code (bytes) |
| --- | --- | --- | --- | ---: | ---: |
| `master` | 26.30, 26.33, 27.47 | 86.45, 87.25, 88.19 | 4,298,796; 4,320,876; 4,330,000 | 63,979 | 19,561,012 |
| Shells | 20.15, 22.25, 20.60 | 57.04, 58.76, 58.56 | 3,066,660; 2,983,620; 3,115,848 | 65,782 | 8,958,935 |
| Fluent handles | 11.40, 10.74, 10.90 | 34.63, 33.00, 36.30 | 1,989,788; 1,979,500; 1,892,176 | 41,693 | 6,288,415 |
| Function API | 2.05, 2.00, 2.12 | 6.73, 6.69, 6.78 | 458,192; 426,972; 457,976 | 6,973 | 1,571,338 |

The caller package has 100 functions, one per schema. Each function creates a node with all eight fields set, queries with one predicate, an order, a limit and two eager-loaded edges, updates one node with a numeric increment, and deletes by predicate.

| Caller variant | Wall (s) | User CPU (s) | Peak RSS (KiB) | Functions | Machine code (bytes) |
| --- | --- | --- | --- | ---: | ---: |
| `master` | 2.57, 2.74, 2.74 | 7.41, 7.92, 8.27 | 645,188; 640,812; 646,968 | 8,866 | 1,342,120 |
| Shells | 3.13, 3.10, 3.11 | 7.47, 6.98, 7.28 | 627,376; 627,740; 642,596 | 7,377 | 1,126,125 |
| Fluent handles | 7.31, 7.37, 7.62 | 22.17, 21.80, 22.57 | 1,419,616; 1,440,300; 1,420,976 | 28,149 | 3,869,221 |
| Function API | 1.27, 1.33, 1.34 | 4.10, 4.25, 4.31 | 262,632; 271,136; 263,612 | 5,220 | 1,142,526 |

The caller does not absorb the missing fluent method sets. The function API caller has 81% fewer compiled symbols than the fluent caller. Most of the function API caller's symbols come from generic functions and their option closures, including 1,810 under `fn.Set` and 1,003 under `fn.With`.

### Root archive symbol breakdown

[`tools/nmsummary.py`](tools/nmsummary.py) groups text symbols by the owner and declaration name in `go tool nm` output. A shaped symbol contains `go.shape` in its name. The groups count symbols, not distinct source declarations.

| Symbol group | Fluent functions | Fluent bytes | Fluent shaped | Function API functions | Function API bytes | Function API shaped |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| API package functions and closures | 1,212 | 376,301 | 12 | 2,015 | 483,151 | 14 |
| Compiler and other imported symbols | 278 | 9,488 | 64 | 74 | 7,512 | 64 |
| Fluent edge methods | 1,604 | 184,639 | 4 | 0 | 0 | 0 |
| Fluent field methods | 8,080 | 1,415,133 | 80 | 0 | 0 | 0 |
| Generated package functions and closures | 2,282 | 607,009 | 1 | 1,880 | 558,924 | 1 |
| Mutation methods | 6,767 | 1,113,239 | 267 | 0 | 0 | 0 |
| Other runtime helpers and wrappers | 1,698 | 96,225 | 986 | 1,057 | 83,981 | 957 |
| Per-schema client and schema methods | 1,010 | 110,197 | 10 | 0 | 0 | 0 |
| Query builder methods | 7,079 | 813,578 | 479 | 11 | 178 | 11 |
| Runtime field and edge descriptor helpers | 1,935 | 437,241 | 934 | 1,935 | 437,241 | 934 |
| SQL helpers and closures | 5,102 | 732,050 | 1,020 | 1 | 351 | 0 |
| Write builder methods | 4,646 | 393,315 | 46 | 0 | 0 | 0 |
| Total | 41,693 | 6,288,415 | 3,903 | 6,973 | 1,571,338 | 1,981 |

The fluent archive contains 18,700 non-shaped query, write, mutation, client and schema method symbols. For example, it has 100 concrete `(*gm.Query[...]).All` symbols for a method promoted from `entrt.Query`. The handles add another 9,600 concrete method symbols: 8,000 for fields and 1,600 for edges. The field and edge method rows account for 1,599,772 bytes, excluding SQL closures. Package-level functions preserve typed handles without emitting those method sets in the generated package.

In the function API root archive, 2,015 API function symbols come from handle constructors, registration and the shared query factory. The 1,880 generated-package symbols include 1,300 initialization closures, 400 edge binding closures and 100 model `String` methods. The 11 query method symbols all belong to one shape, not to the 100 schemas.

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

With Go 1.27, `mkbench.sh` also writes `examples/bench_gm` and `examples/bench_fn`:

```sh
go test ./startgm/
../entrt/spike/tools/bench1.sh bench_gm
python3 ../entrt/spike/tools/loc.py bench_master/ent bench_gm/ent
go test ./bench_gm/smoke
```

To reproduce the four-variant comparison, select Go 1.27.4 and run from `examples/`:

```sh
export GOTOOLCHAIN=local GOMAXPROCS=8
go test ./startfn/
../entrt/spike/tools/mkbench.sh 100
for variant in master spike gm fn; do
    python3 ../entrt/spike/tools/loc.py bench_master/ent "bench_$variant/ent"
    NM_OUTPUT="../.amp/in/orb-backup/$variant-root.nm" ../entrt/spike/tools/bench1.sh "bench_$variant"
    ../entrt/spike/tools/bench1.sh "bench_$variant" caller
done
python3 ../entrt/spike/tools/nmsummary.py ../.amp/in/orb-backup/{gm,fn}-root.nm
```

To regenerate the checked-in function API example, run `python3 ../entrt/spike/tools/genfn.py startgm/ent startfn/ent` and `gofmt -w startfn/ent` from `examples/`.

`apidump` prints the exported API of the packages it is given, including promoted methods and fields. Run it from the repository root, once per variant, and compare the two outputs:

```sh
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_master 'entgo.io/ent/examples/bench_master/ent/...'
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_spike 'entgo.io/ent/examples/bench_spike/ent/...'
```

Both outputs have 63,964 entries. They differ only in six types that became aliases of runtime types: the five error types and `AggregateFunc`.
