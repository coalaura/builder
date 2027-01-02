package obfuscate

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLabels(t *testing.T) {
	table := newCompactTable()

	for i := range 25000 {
		name := fmt.Sprintf("example.org/project/pkg.Function%d", i)
		label := table.label(name, compactPrefix(name))

		if len(label) > 4 || table.reverse[label] != name || table.label(name, compactPrefix(name)) != label {
			t.Fatalf("invalid label %q for %q", label, name)
		}
	}

	if len(table.reverse) != 25000 {
		t.Fatal("duplicate labels")
	}

	specialFrames := []string{"main.main", "runtime.gopanic", "reflect.makeFuncStub", "reflect.methodValueCall", "debugCall32"}

	for _, name := range specialFrames {
		if table.label(name, compactPrefix(name)) != name {
			t.Errorf("changed special frame %q", name)
		}
	}
}

func TestUnknownLinker(t *testing.T) {
	_, err := patchTables([]byte("package ld"))
	if err == nil {
		t.Fatal("accepted unknown linker source")
	}
}

func TestSaveMap(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "private.json")

	err := SaveMap(directory, path)
	if err == nil {
		t.Fatal("accepted missing linker output")
	}

	err = os.WriteFile(filepath.Join(directory, "names.json"), []byte("{}"), 0600)
	if err != nil {
		t.Fatal(err)
	}

	err = SaveMap(directory, path)
	if err != nil {
		t.Fatal(err)
	}

	err = SaveMap(directory, path)
	if !os.IsExist(err) {
		t.Fatalf("expected existing map error, got %v", err)
	}
}
