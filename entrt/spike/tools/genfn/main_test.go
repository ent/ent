//go:build cgo

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGenerateUUID(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/uuid")); err != nil {
		t.Fatal(err)
	}
	mod := fmt.Sprintf("module example.com/uuidtest\n\ngo 1.26.0\n\nrequire entgo.io/ent v0.0.0\nreplace entgo.io/ent => %q\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	if err := generate("./schema", "./ent", "example.com/uuidtest/ent"); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "test", ".").CombinedOutput(); err != nil {
		t.Fatalf("test generated UUID client: %v\n%s", err, out)
	}
}
