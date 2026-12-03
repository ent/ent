// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Command apidump prints the exported API of the given packages: package-level
// declarations, and for every exported type its selectable exported fields and
// its method set, including what is promoted from embedded types.
//
// usage: apidump <module dir> <root import path> <package pattern...>
//
// The patterns are resolved in the module directory. The root import path is
// printed as ROOT, so the output of two copies of a project can be compared.
package main

import (
	"fmt"
	"go/types"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

func main() {
	dir, root := os.Args[1], os.Args[2]
	pkgs, err := packages.Load(&packages.Config{
		Dir:  dir,
		Mode: packages.NeedTypes | packages.NeedName | packages.NeedDeps | packages.NeedImports,
	}, os.Args[3:]...)
	if err != nil {
		panic(err)
	}
	qual := func(p *types.Package) string { return strings.Replace(p.Path(), root, "ROOT", 1) }
	var lines []string
	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			panic(pkg.Errors[0])
		}
		name := strings.Replace(pkg.PkgPath, root, "ROOT", 1)
		scope := pkg.Types.Scope()
		for _, n := range scope.Names() {
			obj := scope.Lookup(n)
			if !obj.Exported() {
				continue
			}
			switch obj := obj.(type) {
			case *types.Func:
				lines = append(lines, fmt.Sprintf("%s func %s%s", name, n, sig(obj.Type(), qual)))
			case *types.Const:
				lines = append(lines, fmt.Sprintf("%s const %s %s = %s", name, n, types.TypeString(obj.Type(), qual), obj.Val()))
			case *types.Var:
				lines = append(lines, fmt.Sprintf("%s var %s %s", name, n, types.TypeString(obj.Type(), qual)))
			case *types.TypeName:
				kind := "type"
				if obj.IsAlias() {
					// An alias is transparent to callers; describe what it denotes.
					kind = "type(alias)"
				}
				under := obj.Type().Underlying()
				desc := fmt.Sprintf("%T", under)
				if _, ok := under.(*types.Struct); !ok {
					desc = types.TypeString(under, qual)
				}
				lines = append(lines, fmt.Sprintf("%s %s %s %s", name, kind, n, desc))
				for _, f := range fields(obj.Type()) {
					lines = append(lines, fmt.Sprintf("%s field %s.%s %s", name, n, f.Name(), types.TypeString(f.Type(), qual)))
				}
				for _, recv := range []types.Type{obj.Type(), types.NewPointer(obj.Type())} {
					ms := types.NewMethodSet(recv)
					for i := 0; i < ms.Len(); i++ {
						m := ms.At(i).Obj()
						if !m.Exported() {
							continue
						}
						ptr := ""
						if _, ok := recv.(*types.Pointer); ok {
							if types.NewMethodSet(obj.Type()).Lookup(m.Pkg(), m.Name()) != nil {
								continue // already listed for the value receiver.
							}
							ptr = "*"
						}
						lines = append(lines, fmt.Sprintf("%s method (%s%s).%s%s", name, ptr, n, m.Name(), sig(ms.At(i).Type(), qual)))
					}
				}
			}
		}
	}
	sort.Strings(lines)
	fmt.Println(strings.Join(lines, "\n"))
}

// sig prints a signature without parameter and result names, which are not part of the API.
func sig(t types.Type, qual types.Qualifier) string {
	s, ok := t.(*types.Signature)
	if !ok {
		return types.TypeString(t, qual)
	}
	tuple := func(t *types.Tuple, variadic bool) string {
		parts := make([]string, t.Len())
		for i := range parts {
			typ := t.At(i).Type()
			if variadic && i == t.Len()-1 {
				parts[i] = "..." + types.TypeString(typ.(*types.Slice).Elem(), qual)
			} else {
				parts[i] = types.TypeString(typ, qual)
			}
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	return tuple(s.Params(), s.Variadic()) + " " + tuple(s.Results(), false)
}

// fields returns the exported fields that can be selected on t, including promoted ones.
func fields(t types.Type) (out []*types.Var) {
	seen := map[string]bool{}
	var walk func(types.Type, int)
	level := []types.Type{t}
	_ = walk
	for len(level) > 0 {
		var next []types.Type
		var found []*types.Var
		for _, t := range level {
			if p, ok := t.Underlying().(*types.Pointer); ok {
				t = p.Elem()
			}
			st, ok := t.Underlying().(*types.Struct)
			if !ok {
				continue
			}
			for i := 0; i < st.NumFields(); i++ {
				f := st.Field(i)
				if f.Exported() && !seen[f.Name()] {
					found = append(found, f)
				}
				if f.Embedded() {
					next = append(next, f.Type())
				}
			}
		}
		for _, f := range found {
			if !seen[f.Name()] {
				seen[f.Name()] = true
				out = append(out, f)
			}
		}
		level = next
	}
	return out
}
