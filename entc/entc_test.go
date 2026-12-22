// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entc_test

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"entgo.io/ent/entc"
	"entgo.io/ent/entc/gen"

	"github.com/stretchr/testify/require"
)

func TestGenerateWithoutVendoredRecorder(t *testing.T) {
	root, err := filepath.Abs("..")
	require.NoError(t, err)
	sums, err := os.ReadFile(filepath.Join(root, "go.sum"))
	require.NoError(t, err)
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Chdir(t.TempDir())
	mod := fmt.Sprintf("module example.com/pets\n\ngo 1.26.0\n\nrequire entgo.io/ent v0.0.0\nreplace entgo.io/ent => %q\n", filepath.ToSlash(root))
	require.NoError(t, os.WriteFile("go.mod", []byte(mod), 0600))
	require.NoError(t, os.WriteFile("go.sum", sums, 0600))
	require.NoError(t, os.MkdirAll("ent/schema", 0755))
	require.NoError(t, os.WriteFile("ent/schema/pet.go", []byte(`package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type Pet struct{ ent.Schema }

func (Pet) Fields() []ent.Field {
	return []ent.Field{field.UUID("id", uuid.UUID{}).Default(uuid.New)}
}
`), 0600))
	require.NoError(t, entc.Generate("./ent/schema", &gen.Config{}))
	files := func() map[string]string {
		data := make(map[string]string)
		require.NoError(t, fs.WalkDir(os.DirFS("ent"), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(os.DirFS("ent"), path)
			data[path] = string(b)
			return err
		}))
		return data
	}
	before := files()
	require.Contains(t, before["pet/where.go"], "func IDEQ(")
	// Resolve the generated packages without fetching dependencies of tests
	// in other modules, which go mod tidy would also load.
	out, err := exec.Command("go", "list", "-deps", "./...").CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("go", "mod", "vendor").CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.DirExists(t, "vendor/entgo.io/ent/internal/schematype")
	require.NoDirExists(t, "vendor/entgo.io/ent/entc")
	t.Setenv("GOFLAGS", "-mod=vendor")
	err = entc.Generate("./ent/schema", &gen.Config{})
	require.ErrorContains(t, err, "entgo.io/ent/entc/load/legacymethods is unavailable")
	require.ErrorContains(t, err, "GOFLAGS=-mod=mod")
	require.Equal(t, before, files())
}
