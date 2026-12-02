// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Command genfn generates the SQL function API directly from an ent schema graph.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"
	"entgo.io/ent/schema/field"
)

//go:embed ent.tmpl
var source string

func main() {
	log.SetFlags(0)
	target := flag.String("target", "", "output directory (required; use a fresh directory)")
	pkg := flag.String("package", "", "output import path (required)")
	flag.Parse()
	if flag.NArg() != 1 || *target == "" || *pkg == "" {
		log.Fatal("usage: genfn -target <output directory> -package <output import path> <schema package>")
	}
	if err := generate(flag.Arg(0), *target, *pkg); err != nil {
		log.Fatal(err)
	}
}

func generate(schema, target, pkg string) error {
	storage, err := gen.NewStorage("sql")
	if err != nil {
		return err
	}
	g, err := entc.LoadGraph(schema, &gen.Config{Target: target, Package: pkg, Storage: storage})
	if err != nil {
		return err
	}
	if err := validate(g); err != nil {
		return err
	}
	names := handleNames(g)
	funcs := maps.Clone(genTemplateFuncs)
	funcs["fnHandles"] = func(n *gen.Type) handles { return names[n] }
	tmpl, err := gen.NewTemplate("fn").Funcs(funcs).Parse(source)
	if err != nil {
		return err
	}
	g.Templates = []*gen.Template{tmpl}
	// This command owns the process. Select only the entc outputs used by the
	// function API; do not render the fluent surface just to discard it.
	gen.Templates = []gen.TypeTemplate{
		{Name: "model", Format: func(n *gen.Type) string { return n.PackageDir() + ".go" }},
		{Name: "meta", Format: func(n *gen.Type) string { return n.PackageDir() + "/" + n.PackageDir() + ".go" }},
		{Name: "helper/fn/handles", Format: func(n *gen.Type) string { return filepath.Join(names[n].Package, "handles.go") }},
	}
	gen.GraphTemplates = []gen.GraphTemplate{
		{Name: "base", Format: "ent.go"},
		{Name: "migrate", Format: "migrate/migrate.go"},
		{Name: "schema", Format: "migrate/schema.go"},
		{Name: "runtime/ent", Format: "runtime.go"},
	}
	// entc creates the metadata package directories but not sibling directories
	// from node template paths.
	for _, h := range names {
		if err := os.MkdirAll(filepath.Join(g.Target, h.Package), 0755); err != nil {
			return err
		}
	}
	return g.Gen()
}

type handles struct{ Package, Binding, Schema string }

func handleNames(g *gen.Graph) map[*gen.Type]handles {
	packages := map[string]bool{"migrate": true}
	bindings := map[string]bool{}
	for _, n := range g.Nodes {
		packages[n.PackageDir()] = true
		bindings[n.Name] = true
	}
	plural := gen.Funcs["plural"].(func(string) string)
	names := make(map[*gen.Type]handles, len(g.Nodes))
	for _, n := range g.Nodes {
		pkg := strings.ToLower(plural(n.Name))
		if packages[pkg] {
			pkg = freeName(pkg+"fn", packages)
		}
		packages[pkg] = true
		binding := freeName("Fn"+n.Name+"Handles", bindings)
		bindings[binding] = true
		vars := map[string]bool{}
		for _, f := range n.Fields {
			vars[f.StructField()] = true
		}
		for _, e := range n.Edges {
			vars[e.StructField()] = true
		}
		schema := "Schema"
		if vars[schema] {
			schema = freeName("SchemaHandle", vars)
		}
		names[n] = handles{Package: pkg, Binding: binding, Schema: schema}
	}
	return names
}

func freeName(base string, used map[string]bool) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	return name
}

func validate(g *gen.Graph) error {
	for _, n := range g.Nodes {
		if !n.HasOneFieldID() || !(n.ID.Type.String() == "int" && !n.ID.UserDefined || uuidID(n)) {
			return fmt.Errorf("%s: the function API prototype requires an implicit int ID or a github.com/google/uuid.UUID ID", n.Name)
		}
		if n.IsView() || n.NumHooks()+n.NumInterceptors()+n.NumPolicy() != 0 {
			return fmt.Errorf("%s: views and schema middleware are not supported", n.Name)
		}
		for _, f := range n.Fields {
			switch f.Type.Type {
			case field.TypeBool, field.TypeTime, field.TypeString, field.TypeInt, field.TypeInt64, field.TypeFloat64:
			default:
				return fmt.Errorf("%s.%s: unsupported field type %s", n.Name, f.Name, f.Type)
			}
			if f.HasGoType() || f.HasValueScanner() || f.IsEdgeField() || f.UpdateDefault || f.Immutable ||
				f.Sensitive() || f.IsDeprecated() {
				return fmt.Errorf("%s.%s: unsupported field configuration", n.Name, f.Name)
			}
		}
		for _, e := range n.Edges {
			if e.Through != nil || e.Immutable || !e.Optional {
				return fmt.Errorf("%s.%s: unsupported edge configuration", n.Name, e.Name)
			}
		}
	}
	return nil
}

func uuidID(n *gen.Type) bool {
	return n.HasOneFieldID() && n.ID.Type.Type == field.TypeUUID &&
		n.ID.Type.String() == "uuid.UUID" && n.ID.Type.PkgPath == "github.com/google/uuid"
}

var genTemplateFuncs = map[string]any{
	"fnUUIDID": uuidID,
	"fnFK": func(n *gen.Type, e *gen.Edge) (string, error) {
		fk, err := e.ForeignKey()
		if err != nil {
			return "", err
		}
		if !e.OwnFK() {
			n = e.Type
		}
		for i, f := range n.UnexportedForeignKeys() {
			if fk == f {
				return fmt.Sprintf("%sNode.FKs[%d]", n.PackageDir(), i), nil
			}
		}
		return "", fmt.Errorf("%s.%s: foreign key %s not found", n.Name, e.Name, fk.StructField())
	},
}
