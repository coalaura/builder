package obfuscate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	// Keep every edit site intact. Matching snippets alone must not authorize a patch.
	out, err := exec.Command("go", "env", "GOROOT", "GOVERSION").Output()
	if err != nil {
		t.Fatal(err)
	}

	root, release, found := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if !found {
		t.Fatalf("unexpected go env output %q", out)
	}

	path := filepath.Join(strings.TrimSuffix(root, "\r"), "src", "cmd", "link", "internal", "ld", "pcln.go")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if linkerHash(release) != "" {
		_, err = patchTables(release, data)
		if err != nil {
			t.Fatal(err)
		}
	}

	_, err = patchTables(release, append(data, '\n'))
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

func TestLinkerHash(t *testing.T) {
	supported := []string{"go1.26.0", "go1.26.12", "go1.27.0", "go1.27.5"}

	for _, release := range supported {
		if linkerHash(release) != pcln126 {
			t.Errorf("wrong linker source for %s", release)
		}
	}

	if linkerHash("go1.25.14") != pcln125 {
		t.Fatal("wrong Go 1.25 linker source")
	}

	unsupported := []string{"", "go1.24.0", "go1.27", "go1.27rc1", "go1.27.0-custom", "go1.28.0", "devel go1.29"}

	for _, release := range unsupported {
		if linkerHash(release) != "" {
			t.Errorf("accepted unreviewed release %q", release)
		}
	}
}
