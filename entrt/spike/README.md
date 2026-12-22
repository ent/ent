# Generic runtime spike

This branch compares four ways to move builder bodies into a shared runtime: one-line shells, fluent generic builders, non-fluent generic functions, and direct generation of a shared SQL query path behind the stock fluent API. It is evidence for a plan, not a change to merge.

The legacy shell variant keeps the exported API of the generated packages. The getting-started example uses the stock templates by default. The benchmark still generates the legacy shells under `examples/bench_spike/`.

## Legacy fluent shells

| Path | Content |
| --- | --- |
| [`examples/start/ent/` at `b1f4da6d2`](https://github.com/ivanvanderbyl/ent/tree/b1f4da6d27827382f6399b95f29704492ebd2864/examples/start/ent) | The historical shell output for the getting-started schema. `schema.go` binds descriptors, builder files contain the fluent shells, and `user/mutation.go` contains typed mutation accessors. |
| `entrt/` | The runtime. `node.go` holds descriptors and decoding, `query.go` queries and eager loading, `builder.go` create, update and delete, `mutation.go` mutation state. |
| `examples/start/check/` | A test of paths that `start.go` does not cover: eager loading, hooks, interceptors, transactions, and old values. |

### Limits of the legacy shells

- **The legacy shells are not produced by entc.** `tools/genshells.py` uses a hard-coded copy of the getting-started schema. `tools/gen2.py` uses a hard-coded copy of the synthetic benchmark schema.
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
u, err := fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 30), fn.Set(users.Name, "a8m"))
teams, err := fn.All(ctx, fn.From(c, groups.Schema,
    fn.Where(fn.EQ(groups.Name, "GitHub")),
    fn.With(groups.Users, fn.With(users.Cars)),
))
```

The field value, node and identifier types are checked at the call site. The schema handle carries the ID type, so the caller does not pass an ID field separately to `GetID` or `IDs`. Query options carry the source node type, and nested eager-load options carry the edge's target node type.

```go
p, err := fn.GetID(ctx, c, projects.Schema, projectID) // projectID is uuid.UUID
ids, err := fn.IDs(ctx, fn.Neighbors(c, p, projects.Members)) // []int
u, err := fn.UpdateOne(ctx, c, users.Schema, user, fn.Add(users.Age, 1))
```

`All`, `Only`, `Create` and `UpdateOne` return typed nodes from the runtime. Eager loads retain typed slices and pass a view of the slice to the relation loader. The loader still uses erased descriptors to scan fields and match heterogeneous rows. It does not copy a result slice to or from `[]any`.

`fn.Use` registers a hook with a typed `fn.Mutation[N, ID]`. `fn.Get`, `fn.SetField` and `fn.MutationID` read or change that mutation without exposing fields of other schemas. `fn.Intercept` accepts a typed query callback and a typed `[]N` result callback. It runs for direct queries and eager loads, but not for `Count`, `IDs` or `Pluck`. `fn.UseAll` and `fn.InterceptAll` retain the `ent.Mutation` and `ent.Query` interfaces. Node-returning operations use the typed result produced by the terminal operation rather than a replacement returned by a middleware callback.

```go
fn.Intercept(c, users.Schema, func(_ context.Context, q fn.Source[*ent.User, int]) error {
    fn.Apply(q, fn.Where(fn.EQ(users.Age, 30)))
    return nil
}, func(_ context.Context, rows []*ent.User) error {
    return nil // Observe the typed result here.
})
```

`fn.Add` returns an update-only change. `fn.Create` accepts setters and links; `fn.Update` and `fn.UpdateOne` also accept increments. The runtime still validates field values and relationship constraints and rejects primary key writes after creation. This API does not require generic methods and builds with Go 1.26.

| Path | Content |
| --- | --- |
| [`fn/fn.go`](fn/fn.go) | The functions, typed handles and options, and adapters to `entrt`. |
| [`examples/startfn/ent`](../../examples/startfn/ent) | Generated models, migration tables and handles for the getting-started schema and its UUID extension. |
| [`examples/startfn/start_test.go`](../../examples/startfn/start_test.go) | SQLite checks for hooks, interceptors and typed traversal and eager loading across UUID and integer IDs. |
| [`tools/genfn`](tools/genfn) and [`tools/gencaller.py`](tools/gencaller.py) | The declaration generator and matched caller workloads. |

The function API is SQL only and does not provide the complete fluent API. The synthetic compile workload uses integer IDs for every variant.

### Direct generation prototype

[`tools/genfn`](tools/genfn) loads the Go schema into an entc graph once. It generates models, typed handles and a minimal SQL client from that graph, and uses the existing entc templates for migration, schema metadata, defaults and validators. It does not generate or rewrite the fluent API. Both `mkbench.sh` and the checked-in example use this generator.

From `examples/`, generate into a fresh output directory:

```sh
go run entgo.io/ent/entrt/spike/tools/genfn \
  -target ./bench_fn/direct/ent \
  -package entgo.io/ent/examples/bench_fn/direct/ent \
  ./start/ent/schema
go build ./bench_fn/direct/ent/...
```

The direct generator supports implicit integer IDs and `github.com/google/uuid.UUID` IDs. On create, a UUID ID comes from `fn.Set(projects.ID, id)` or from the schema's default function. An explicit ID takes precedence over the default. Use `fn.GetID(ctx, c, projects.Schema, id)` for a typed lookup. Integer and UUID nodes can link to each other through edges. The generator does not support composite IDs, non-ID UUID fields, explicit edge fields, or schema middleware. The generated client does not include transactions. The tests use synthetic schemas, and the generation measurements below use integer IDs.

### Sibling handle packages

The generated `ent/users` package publishes `users.Schema`, `users.ID`, and one variable per field and edge. The generated `ent/user` metadata and predicate package remains separate. The handle package imports the root `ent` package and initializes its variables from one typed binding function. The binding returns values rather than exposing mutable runtime descriptors or moving registration into the sibling package. The root keeps every node and edge descriptor, query factory and mutation registration. As a result, `fn.With(users.Cars)` and `fn.Traverse(source, users.Cars)` work without importing `ent/cars`, as verified by [the isolated SQLite test](../../examples/startfn/nohandles/query_test.go).

Package names use entc's plural rule in lowercase. For an unchanged plural, entc already appends `Slice`, so `Sheep` uses `sheepslice`. If the result conflicts with an existing package, the generator appends `fn` and a number if needed. The schema variable is `Schema` unless a field or edge already has that name. In that case it is `SchemaHandle`, or `SchemaHandle2` and so on until the name is free.

### Original generator comparison

On the 100-schema workload, generation took 1.74, 1.46 and 1.39 s with `genfn`, compared with 5.13, 5.28 and 5.40 s for `ent generate`, `gen2.py`, `gengm.py` and `genfn.py` with their formatting and copy steps. Both pipelines started with fresh copies of the same schemas, used prebuilt generator binaries on Go 1.27.4 with `GOMAXPROCS=8`, and ran after one warm-up. The timings include schema loading, emission and formatting, not compilation of the emitted Go. The direct output had 44,636 lines compared with 42,940 from the rewrite pipeline; the outputs differ in layout and client surface.

`go tool nm -size -type` found 7,690 text symbols in the direct root archive and 6,973 in the rewritten root archive. The direct archive emitted 700 more closure symbols under `entrt.Many` and `entrt.One`; it did not emit more bodies for those functions. The matched caller archives both had 5,220 text symbols and 1,142,526 text bytes. Generated-package rebuild time was not measured for the direct output.

[Buf's plugin protocol](https://buf.build/blog/missing-guide-to-protobuf-plugins) gives each emitter compiled descriptors, not another emitter's source. This prototype uses the same separation in-process with `*gen.Graph`. Buf can also run independent plugin invocations concurrently. This prototype retains entc's existing parallel formatting and does not add concurrency, a plugin protocol, or a graph cache.

### Original four-variant measurements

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

### Typed function API rebuilds

The synthetic project has 100 integer-ID schemas with eight fields and four edges each. The UUID-capable baseline is `743dd6276`. The typed API uses the same direct generator as that baseline, so the budget comparison does not mix generator layouts. Both direct outputs fit the budget of 9,000 root and 7,000 caller text symbols. The typed schema handle did not require a per-schema generic method set. Passing a separate typed ID field to lookup and projection would make more call sites carry the ID handle; the measurements compare whole revisions, not that alternative in isolation.

| Function API output | Generated lines | Non-comment lines |
| --- | ---: | ---: |
| Original Python rewrite `85d1324dd` | 42,940 | 30,882 |
| Baseline `743dd6276` | 44,636 | 34,881 |
| Typed API | 44,836 | 34,981 |

| Package and revision | Wall (s) | User CPU (s) | Peak RSS (KiB) | Functions | Text bytes |
| --- | --- | --- | --- | ---: | ---: |
| Original root `85d1324dd` | 2.27, 2.22, 2.20 | 6.29, 6.53, 6.75 | 467,128; 443,480; 462,608 | 6,973 | 1,571,338 |
| Baseline root | 2.19, 2.17, 2.29 | 6.84, 6.66, 6.73 | 426,808; 432,752; 436,740 | 7,695 | 1,801,736 |
| Typed root | 2.44, 2.36, 2.36 | 7.19, 7.05, 7.05 | 431,464; 436,444; 426,016 | 7,869 | 1,878,681 |
| Original caller `85d1324dd` | 1.46, 1.46, 1.56 | 4.26, 4.09, 4.48 | 264,144; 267,176; 279,732 | 5,220 | 1,142,526 |
| Baseline caller | 1.68, 1.78, 1.72 | 5.20, 5.40, 5.24 | 316,864; 318,156; 313,768 | 5,220 | 1,364,902 |
| Typed caller | 1.22, 1.23, 1.17 | 3.20, 3.20, 3.17 | 218,508; 220,424; 222,244 | 2,796 | 1,036,715 |

`nmsummary.py` groups the direct generator root archives. The 100 added generated symbols are model allocators. The added query symbols belong to the shared builder and to shape or interface wrappers, not method sets for the 100 models. Setters now pass a value and field name instead of a closure for each call, reducing the caller symbol count.

| Root symbol group | Baseline functions | Baseline bytes | Typed functions | Typed bytes |
| --- | ---: | ---: | ---: | ---: |
| API package functions and closures | 2,015 | 483,151 | 2,015 | 518,192 |
| Compiler and other imported symbols | 66 | 6,160 | 66 | 6,160 |
| Generated package functions and closures | 1,906 | 628,245 | 2,006 | 651,145 |
| Other runtime helpers and wrappers | 1,062 | 84,761 | 1,086 | 92,417 |
| Query builder methods | 11 | 178 | 61 | 11,526 |
| Runtime field and edge descriptor helpers | 2,635 | 599,241 | 2,635 | 599,241 |
| Total | 7,695 | 1,801,736 | 7,869 | 1,878,681 |

Use Go 1.27.4 with `GOTOOLCHAIN=local GOMAXPROCS=8`. From `examples/`, run `bash ../entrt/spike/tools/mkbench.sh 100` at the typed revision before sibling handle packages (`7f9ce39da`). For `743dd6276`, copy the 100 generated schema sources into `bench_fn/schema` and run the generator and caller emitter directly because `mkbench.sh` at that revision still invokes the Python rewrite:

```sh
go run -mod=mod ../entrt/spike/tools/genfn -target ./bench_fn/ent \
  -package entgo.io/ent/examples/bench_fn/ent ./bench_fn/schema
python3 ../entrt/spike/tools/gencaller.py bench_fn 100
gofmt -w bench_fn/caller
```

In each checkout, run `python3 ../entrt/spike/tools/loc.py bench_master/ent bench_fn/ent`, then `bash ../entrt/spike/tools/bench1.sh bench_fn` and `bash ../entrt/spike/tools/bench1.sh bench_fn caller`. Set `NM_OUTPUT` to retain each root archive's symbol listing. Pass the two listings to `python3 ../entrt/spike/tools/nmsummary.py` for the breakdown.

### SQLite runtime measurements

Each column lists three runs in order. The original function API and both fluent reference builds use the runtime from `85d1324dd`. Run `bash ../entrt/spike/tools/mkbench.sh 100` there and copy `bench_fn_test.go.tmpl` from `7f9ce39da` to `bench_fn/smoke/bench_test.go`. The typed build's `mkbench.sh` already copies it. With Go 1.27.4 and `GOMAXPROCS=8`, run `go test ./bench_master/smoke ./bench_spike/smoke ./bench_fn/smoke -run '^$' -bench . -benchmem -count 3 -p 1` at the original revision and only `./bench_fn/smoke` at the typed revision. The timed operations use in-memory SQLite and exclude data setup.

| Workload and variant | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| Query all, `master` | 18,737,254; 18,552,245; 19,553,450 | 3,950,502; 3,950,485; 3,950,473 | 114,356; 114,356; 114,356 |
| Query all, shells | 20,337,662; 21,405,861; 20,286,868 | 3,957,844; 3,957,746; 3,957,759 | 114,361; 114,361; 114,361 |
| Query all, original functions | 21,305,773; 19,836,023; 21,149,884 | 4,080,619; 4,080,627; 4,080,632 | 114,362; 114,362; 114,362 |
| Query all, typed functions | 21,532,883; 22,930,867; 21,446,619 | 3,790,569; 3,790,645; 3,790,566 | 114,359; 114,359; 114,359 |
| Eager query, `master` | 19,044,198; 19,065,580; 19,190,247 | 4,513,137; 4,513,128; 4,513,130 | 124,705; 124,705; 124,705 |
| Eager query, shells | 21,083,283; 21,555,647; 21,594,475 | 4,605,615; 4,605,608; 4,605,615 | 124,721; 124,721; 124,721 |
| Eager query, original functions | 24,113,512; 23,460,686; 23,208,355 | 4,646,711; 4,646,601; 4,646,603 | 124,720; 124,720; 124,720 |
| Eager query, typed functions | 24,118,365; 23,386,949; 22,806,837 | 4,480,725; 4,480,734; 4,480,737 | 124,739; 124,739; 124,739 |
| Create/update, `master` | 102,539; 93,998; 102,044 | 11,823; 11,811; 11,811 | 288; 288; 288 |
| Create/update, shells | 97,411; 103,966; 114,755 | 12,485; 12,483; 12,483 | 291; 291; 291 |
| Create/update, original functions | 104,485; 102,051; 100,587 | 12,395; 12,394; 12,395 | 290; 290; 290 |
| Create/update, typed functions | 120,108; 112,264; 111,651 | 12,583; 12,570; 12,571 | 291; 291; 291 |

Typed rows reduce the bytes allocated per 5,000-row query by about 290 KB and per eager-load query by about 166 KB. They do not improve timings consistently in these runs. The create/update workload took longer with the typed API. The tests do not measure remote database time, distinct causes of those timing changes, or rollout behaviour on application schemas.

### Cost of 100 sibling handle packages

The baseline is the typed function API at `7f9ce39da`, with handles in the root package. Both measurements use Go 1.27.4, `GOTOOLCHAIN=local`, `GOMAXPROCS=8`, the same 100 integer-ID schemas and all 100 caller functions. Run `bash ../entrt/spike/tools/mkbench.sh 100` from `examples/` at each revision. Run `bash ../entrt/spike/tools/bench1.sh bench_fn` and the same command with `caller` to count archive text symbols and bytes. Run [`benchdeps.sh`](tools/benchdeps.sh) from the current revision with `bash ../entrt/spike/tools/benchdeps.sh bench_fn` against both generated layouts.

`benchdeps.sh` times `go build ./bench_fn/caller` after changing an unused exported constant in `ent`. The constant forces a root cache miss and a new export hash. An untimed `go build -x ./bench_fn/caller` confirmed that the compiler rebuilt two packages before the move (root and caller) and 102 after (root, handle packages and caller). Other dependencies stayed cached.

| Handle location | Root functions | Root text bytes | Caller functions | Caller text bytes |
| --- | ---: | ---: | ---: | ---: |
| Root structs | 7,869 | 1,878,681 | 2,796 | 1,036,715 |
| Sibling packages | 8,673 | 2,187,693 | 2,796 | 1,036,715 |

| Handle location | Wall (s) | User CPU (s) | Peak RSS (KiB) |
| --- | --- | --- | --- |
| Root structs | 3.23; 3.15; 3.18 | 9.42; 9.56; 9.53 | 444,376; 429,072; 420,492 |
| Sibling packages | 4.77; 5.32; 6.10 | 18.16; 17.95; 18.85 | 475,532; 480,408; 478,852 |

Median wall time increased from 3.18 s to 5.32 s, an increase of 2.14 s. The caller archive did not change in text size or symbol count. The root archive gained 804 text symbols and 309,012 text bytes, including the new binding functions. This comparison includes both the added packages and the corresponding root registration and binding changes. It does not isolate the cost of a package with no declarations. The root and caller stayed within their 9,000 and 7,000 symbol budgets.

### Linked SQLite binaries

`gencaller.py` writes a `link` command next to each caller package. The command imports `go-sqlite3`, creates the same in-memory schema, and executes all 100 caller functions. Each default binary ran successfully, and `go tool nm` found all 100 `caller.UseTnnn` functions in each. Sizes are exact file bytes on Linux amd64 with Go 1.27.4, not sums of archive text.

| Variant | Default bytes | `-ldflags="-s -w"` bytes |
| --- | ---: | ---: |
| `master` | 66,489,728 | 48,132,456 |
| Fluent shells | 55,922,008 | 38,198,248 |
| Fluent generic-method handles | 39,683,280 | 26,463,336 |
| Function API with sibling handles | 24,455,416 | 16,583,368 |

From `examples/` on the sibling-handle revision, run `bash ../entrt/spike/tools/mkbench.sh 100` and then:

```sh
out=../.amp/in/orb-backup
mkdir -p "$out"
for variant in master spike gm fn; do
    go build -o "$out/$variant-default" "./bench_$variant/link"
    go build -ldflags='-s -w' -o "$out/$variant-stripped" "./bench_$variant/link"
    stat -c '%n %s' "$out/$variant-default" "$out/$variant-stripped"
done
```

The function API binary is about 63% smaller than `master` with default flags and 66% smaller when stripped. The experiment does not isolate the effect of symbol-name length from changes in generated code and other linker metadata.

### Link flags on reference-only binaries

[`benchlink.sh`](tools/benchlink.sh) builds a separate program that stores all 100 `caller.UseTnnn` functions in a slice and prints its length. It neither executes the functions nor opens a database. The script checks that all 100 caller functions appear in each default binary. From `examples/`, run `bash ../entrt/spike/tools/mkbench.sh 100` and `bash ../entrt/spike/tools/benchlink.sh` with Go 1.27.4, `GOTOOLCHAIN=local` and `GOMAXPROCS=8`. The results below are file sizes in bytes on Linux amd64.

| Variant | Default | `-ldflags=-w` | `-ldflags="-s -w"` | `-gcflags=all=-l` | `-gcflags=all=-l -ldflags="-s -w"` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `master` | 64,277,790 | 52,808,108 | 46,706,951 | 48,038,486 | 35,447,047 |
| Fluent shells | 53,017,608 | 44,878,382 | 36,770,055 | 44,429,589 | 30,474,503 |
| Fluent generic-method handles | 36,739,064 | 31,022,942 | 25,252,103 | 31,483,699 | 21,385,479 |
| Function API with sibling handles | 20,926,495 | 16,794,997 | 15,155,463 | 18,438,433 | 13,402,375 |

`go tool nm -size` counts `T` and `t` symbols and sums their text sizes. The root archive includes compiler-emitted functions from packages instantiated in the root package. In the binary, a symbol that contains the root import path can belong to a generated subpackage or a generic instantiation elsewhere. A root-prefixed name starts with the root import path followed by a dot and excludes both cases. Neither binary filter is a symbol-by-symbol intersection with the archive.

| Variant | Root archive symbols / bytes | Default binary, contains root path: symbols / bytes | Default binary, root prefix: symbols / bytes |
| --- | ---: | ---: | ---: |
| `master` | 63,979 / 19,561,012 | 55,565 / 19,452,634 | 47,260 / 17,224,486 |
| Fluent shells | 65,388 / 8,685,559 | 63,141 / 8,324,668 | 42,636 / 5,725,920 |
| Fluent generic-method handles | 41,894 / 6,346,426 | 26,738 / 4,213,719 | 2,233 / 593,271 |
| Function API with sibling handles | 8,673 / 2,187,693 | 2,609 / 1,397,363 | 2,104 / 990,615 |

The earlier reference-only build at `7f9ce39da` in a different orb reported `master` at 64,220,774 bytes by default and 46,653,703 when stripped. Those results are within 0.12% of this run, and both runs count 47,260 root-prefixed `master` symbols. The earlier function API build was 20,223,611 bytes by default and 14,516,487 when stripped. That revision had handles in the root package instead of sibling packages. The two runs also used different build paths and harnesses, so the byte differences cannot be attributed solely to the handle layout.

### Reflection and unused methods in the linked binary

Go's linker marks exported methods of reachable types live if it encounters a reachable `REFLECTMETHOD` symbol. The compiler sets this flag for dynamic reflection lookups such as `reflect.Type.Method(i)` or `reflect.Value.MethodByName(name)` with a nonconstant name.

In the `master` reference binary, generated `ent.init.0` calls `T000.Fields`. `Fields` converts a `*field.stringBuilder` to `ent.Field`. The linker propagates interface visibility from the builder through `*field.Descriptor`, `Descriptor.Info` and `TypeInfo.RType` to `*field.RType`. It retains `(*RType).Implements(reflect.Type) bool` because its name and signature match the reached `reflect.Type.Implements` interface method. This does not require an actual call to Ent's method. Reached calls to the standard method include `database/sql.callValuerValue`, `encoding/json/v2.implements`, `dialect/sql.supportsScan` and `field.(*Descriptor).checkGoType`. This path does not need an enum field. Replacing all four `TypeInfo` forwarders (`ValueScanner`, `Validator`, `Valuer` and `Stringer`) with stubs left 422 linked `T000` method symbols.

These links use the reference-only program, the stock Go 1.27.4 linker on Linux amd64, and all 100 caller functions. The `T000` counts include compiler wrappers. Root text counts use `go tool nm -size` and only `T` and `t` names that start with the root import path followed by a dot. File sizes are measured separately with default flags and `-ldflags="-s -w"`.

| Reference build | Linked / compiled `T000` method symbols | Linked root-prefixed text symbols / bytes | Default file bytes | Stripped file bytes |
| --- | ---: | ---: | ---: | ---: |
| `master`, stock | 422 / 448 | 47,260 / 17,224,486 | 64,278,302 | 46,706,951 |
| `master`, diagnostic `RType.Implements` stub | 55 / 448 | 6,410 / 7,514,619 | 26,906,529 | 20,754,695 |
| Fluent compatibility shells, stock | 368 / 393 | 42,636 / 5,725,920 | 53,017,440 | 36,770,055 |
| Fluent compatibility shells, diagnostic `RType.Implements` stub | 18 / 393 | 3,705 / 1,017,050 | 19,032,476 | 13,824,263 |

Independent dynamic lookups can remove the gain. With the Ent stub in place, calling either `migrate.DefaultFormatter.Format` or `field.String(...).GoType(namedString(...))` restored the `master` count to 422 linked `T000` method symbols and 47,260 root-prefixed text symbols (17,224,486 bytes). The formatter reaches `text/template.(*state).evalField` and its `MethodByName` lookup. The custom field reaches `methods` in [`schema/field/field.go`](../../schema/field/field.go) and its `Method(i)` lookup. The stubbed SQLite execution workload that calls `Schema.Create` linked 51 `T000` method symbols and had no reachable `REFLECTMETHOD`. Importing Atlas or calling that SQLite migration path was not sufficient to trigger the rule; linking template execution was.

No compatible Ent-only fix was selected. One option is a Go linker improvement that avoids retaining Ent's method for an unrelated `reflect.Type` interface call. This requires a change outside Ent and would not remove genuinely reachable reflection. The other option is to change Ent's public descriptor API so arbitrary method-set inspection is not part of the runtime-visible contract. `RType.Methods` is public, can be populated by callers and is serialized as JSON. Checks for a fixed set of known interfaces cannot answer arbitrary callers, and the private live `reflect.Type` is absent from deserialized or caller-built descriptors. Neither approach substitutes for `Implements` without relaxing a constraint.

#### Reproduce the reflection diagnostics

From `examples/`, run `bash ../entrt/spike/tools/mkbench.sh 100` with Go 1.27.4, `GOTOOLCHAIN=local` and `GOMAXPROCS=8`. Recreate the reference-only main used by `benchlink.sh` in a scratch file. For `bench_master` or `bench_spike`, use:

```bash
variant=bench_master
mkdir -p ../.amp/in/orb-backup
out=$(realpath ../.amp/in/orb-backup)
{
    printf 'package main\nimport "entgo.io/ent/examples/%s/caller"\nvar sink = []any{\n' "$variant"
    sed -nE 's/^func (UseT[0-9]+)\(.*/caller.\1,/p' "$variant/caller/caller.go"
    printf '}\nfunc main() { println(len(sink)) }\n'
} >"$out/reference.go"
go build -o "$out/reference" "$out/reference.go"
go build -ldflags='-s -w' -o "$out/reference-stripped" "$out/reference.go"
go tool nm -size "$out/reference" >"$out/reference.nm"
go build -ldflags=-dumpdep -o "$out/reference-trace" "$out/reference.go" >"$out/reference.trace" 2>&1
```

Count method symbols with the root prefix followed by `.(*T000` and check that `go tool nm` finds 100 `caller.UseTnnn` symbols. For each control, save edited source copies outside the source tree. Map each original absolute path to its replacement absolute path in a Go overlay JSON file of the form `{"Replace":{"/original.go":"/copy.go"}}`. Repeat the build commands with `go build -overlay <overlay.json>` and a separate output name.

1. To measure the method-retention change, replace the body of `(*RType).Implements` in [`schema/field/type.go`](../../schema/field/type.go) with `return false`. Run the stock and stub builds for both reference variants. For the separate forwarder control, preserve `Implements` and replace only the four `TypeInfo` forwarder bodies with `return false`.
2. To test the template hypothesis, leave Ent unchanged and omit the `ptr.MethodByName(fieldName)` branch in Go's `src/text/template/exec.go`. The trace loses the template's flag but keeps 422 `T000` method symbols. To measure independent triggers in the stubbed `master` build, add `migrate.DefaultFormatter.Format(&migrate.Plan{})` to `main` in one run and `field.String("n").GoType(namedString("")).Descriptor()` with `type namedString string` in another. For the SQLite control with the stub overlay, build `./bench_master/link` instead of `reference.go`.
3. To inspect conservative interface retention without the broad reflection rule, build `cmd/link` with an overlay that removes `d.reflectSeen = d.reflectSeen || d.ldr.IsReflectMethod(symIdx)` in Go's `src/cmd/link/internal/ld/deadcode.go`. In the same file, log `d.ldr.SymName(symIdx)` and the decoded method signature in the `R_USEIFACEMETHOD` case for `m.name == "Implements"`. Use `go build -toolexec <wrapper>` with a wrapper that replaces the `link` tool with this binary and forwards every other tool unchanged. Build the unmodified reference main with `-ldflags=-dumpdep` to inspect the dependency and interface-call edges. `(*RType).Implements` is the only flagged symbol still reachable with the broad rule disabled, and the link retains 55 `T000` method symbols.

The overlays are diagnostic controls, not safe optimizations. They change interface checks or the linker's treatment of code that applications can use.

## SQLite runtime profile

The typed function API with sibling handle packages (`31c201507`) was slower than the stock fluent generator in three SQLite workloads. The measurements use Go 1.27.4, Linux amd64, eight logical CPUs, and the 100-schema fixture. Each row compares the medians of ten paired 2-second runs. The runner alternates variant order.

| Workload | Stock wall time/op | Typed wall time/op | Change | Stock → typed bytes/op | Stock → typed allocs/op |
|---|---:|---:|---:|---:|---:|
| Query all | 19.007112 ms | 21.537528 ms | +13.31% (p=.001) | 3,950,489 → 3,790,572 | 114,356 → 114,359 |
| Query with edges | 20.8767435 ms | 24.045454 ms | +15.18% (p<.001) | 4,513,136 → 4,480,734 | 124,705 → 124,739 |
| Create and update | 98.018 µs | 110.825 µs | +13.07% (p<.001) | 11,812 → 12,572 | 288 → 291 |

Fixed-iteration CPU profiles exclude setup, background GC, and unrelated stacks. CPU samples measure time on CPU, not wall time. The SQLite-driver column includes cgo; the cgo column is a subset.

| Workload | Stock → typed driver CPU/op | Stock → typed cgo CPU/op | Stock → typed non-driver foreground CPU/op | Stock → typed row binding CPU/op |
|---|---:|---:|---:|---:|
| Query all | 14.673 → 13.713 ms | 9.274 → 9.214 ms | 5.448 → 7.290 ms | 2.203 → 3.930 ms |
| Query with edges | 14.517 → 13.886 ms | 10.183 → 9.307 ms | 7.154 → 9.217 ms | 1.932 → 4.428 ms |
| Create and update | 70.90 → 68.34 µs | 58.96 → 56.21 µs | 40.87 → 49.19 µs | 0.98 → 2.48 µs |

Repeated column-name lookups account for 1.870 ms/op of typed query-all CPU and 2.018 ms/op with edges. They are the largest measured cost in row binding. Eager join CPU excluding descendant queries rises from 0.862 to 1.084 ms/op. For writes, row binding, mutation construction and application, and SQL spec construction all contribute; none alone explains the 8.32 µs/op non-driver increase.

Separate eight-run, one-second controls compared the same typed workloads. Moving handles to sibling packages did not show a timing difference in any workload (p≥.328). An uncommitted overlay that cached column descriptors per query reduced query-all time from 21.86 to 19.99 ms/op (−8.58%, p<.001), but did not establish an eager-query improvement (23.01 to 22.44 ms/op, p=.328). An overlay that removed redundant field resets and allocated mutation bookkeeping maps lazily reduced write allocations from 291 to 286 per operation and bytes/op by 1.90%, without a timing improvement (106.9 to 110.4 µs/op, p=.382). Both overlays preserved the API and kept 8,673 root and 2,796 caller compiled functions. Neither overlay is included. No other SQL driver was measured.

Use `benchstat` from `golang.org/x/perf` for the paired summary. Run from `examples/`:

```sh
export GOTOOLCHAIN=local GOMAXPROCS=8
../entrt/spike/tools/mkbench.sh 100
../entrt/spike/tools/benchruntime.sh /path/to/results
python3 ../entrt/spike/tools/runtimeprofile.py /path/to/results
```

## Direct generation behind the fluent API

Set `gen.Config.GenericBuilders` to `true` in `entc.Generate` to select the shared SQL query path. The zero value keeps stock generation. The setting has no effect on non-SQL generation.

```go
err := entc.Generate("./ent/schema", &gen.Config{GenericBuilders: true})
```

The generated API is unchanged. For example, the same caller can run `client.User.Query().Where(user.AgeEQ(30)).WithCars().All(ctx)` with either output. The query templates emit concrete builders, named methods, typed predicates, and eager loaders from the same schema graph. [`entrt/fluent_query.go`](../fluent_query.go) assembles the common SQL query spec from `ent.QueryContext` and runs query preparation and interceptors. The shared create path delegates SQL execution but keeps a concrete hook slice on each builder. The mutation runtime uses a non-generic view of the generated mutation's inline slots, so a shallow copy still has its own scalar slots. Updates, deletes, upserts, eager loaders, and migrations still use the stock paths.

The [query runtime example](../../examples/queryruntime/ent) uses all eight SQL and schema features in its [generator configuration](../../examples/queryruntime/ent/entc.go). Its [task schema](../../examples/queryruntime/ent/schema/task.go) has a hook, a privacy policy, UUIDs, an enum, a JSON field, and an explicit edge field. Compare its [query builder](../../examples/queryruntime/ent/task_query.go) with its [create and upsert builders](../../examples/queryruntime/ent/task_create.go) to see which paths use the runtime. From `examples/`, regenerate it with `go generate ./queryruntime/ent`.

Run the matched benchmark with Go 1.27.4 on eight cores:

```sh
GOTOOLCHAIN=local GOMAXPROCS=8 bash entrt/spike/tools/benchfluent.sh
```

The benchmark generates two outputs from the same 100-schema input. It times a prebuilt generator in fresh output directories, without a source rewrite. It then measures the root package, a single caller containing 100 functions, 100 separate calling packages after a root export change, and one edited single-function caller with the root cached. It checks the compiler trace to confirm which packages rebuilt. The root export size is the size of the archive's `__.PKGDEF` member, not the size of the whole archive.

The blank importer must emit zero text symbols and an object no larger than stock. The full archive is also reported because export metadata can grow when the opt-in code adds an import. The single-schema fluent caller checks the full archive against stock: unlike a blank import, it can expose generic method instantiation triggered by using the generated API.

### Inlining control for the legacy fluent shells

The legacy shell benchmark and this direct query path use different implementations. For the legacy comparison, rerun `bench1.sh <variant> caller` with `GOFLAGS=-gcflags=entgo.io/ent/examples/<variant>/caller=-l`. To disable inlining in all Ent packages, including the caller, use `GOFLAGS=-gcflags=entgo.io/ent/...=-l`.

| Inlining | Stock caller wall | Shell caller wall | Stock text symbols | Shell text symbols |
| --- | ---: | ---: | ---: | ---: |
| Default | 3.28 s | 3.89 s | 8,866 | 7,378 |
| Disabled in caller | 0.68 s | 2.67 s | 166 | 6,624 |
| Disabled across Ent and caller | 0.73 s | 2.78 s | 166 | 6,624 |

Wall times are medians of three. Stock loses most of its caller symbols when inlining is disabled. Most legacy shell symbols remain even when all Ent packages are built with inlining disabled, so inlining is not required for the legacy shell caller to emit them.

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

`mkbench.sh` also writes `examples/bench_fn`. With Go 1.27 it writes `examples/bench_gm`:

```sh
go test ./startgm/
../entrt/spike/tools/bench1.sh bench_gm
python3 ../entrt/spike/tools/loc.py bench_master/ent bench_gm/ent
go test ./bench_gm/smoke
```

To reproduce the original four-variant comparison, check out `85d1324dd`, select Go 1.27.4 and run from `examples/`:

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

To regenerate the checked-in function API example, run `go generate ./startfn/schema` from `examples/`. Run `bash ../entrt/spike/tools/check-fn-types.sh` to verify that the compiler rejects each invalid call.

`apidump` prints the exported API of the packages it is given, including promoted methods and fields. Run it from the repository root, once per variant, and compare the two outputs:

```sh
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_master 'entgo.io/ent/examples/bench_master/ent/...'
go run ./entrt/spike/tools/apidump examples entgo.io/ent/examples/bench_spike 'entgo.io/ent/examples/bench_spike/ent/...'
```

Both outputs have 63,964 entries. They differ only in six types that became aliases of runtime types: the five error types and `AggregateFunc`.
