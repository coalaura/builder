package obfuscate

import (
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const extraLinkerSource = `
//line unrelated.go:123
func unrelated() {
	// state.generatePctab(ctxt, funcs)
	_ = "expandFile(filename)"
	_ = len(ctxt.loader.SymName(s)) + 1
}
`

type changedTableCase struct {
	name   string
	before string
	after  string
}

func TestPatchTables(t *testing.T) {
	source := linkerSourceFile(t)

	// A lookalike outside the target methods must stay byte-for-byte intact.
	source = strings.ReplaceAll(source, "expandFile(filename)", "expandFile( /* keep */ filename )")

	alignments := []string{"1, ", ""}

	for _, alignment := range alignments {
		input := strings.ReplaceAll(source, ", 1, writeFuncNameTab)", ", "+alignment+"writeFuncNameTab)")
		input = strings.ReplaceAll(input, ", 1, writeFiletab)", ", "+alignment+"writeFiletab)")

		code, err := patchTables([]byte(input + extraLinkerSource))
		if err != nil {
			t.Fatal(err)
		}

		if !strings.HasSuffix(code, extraLinkerSource) || strings.Count(code, "compactFunction(ctxt.loader.SymName(s))") != 2 || strings.Count(code, "compactFile(expandFile( /* keep */ filename ))") != 2 || strings.Count(code, "saveNames()") != 1 {
			t.Fatal("unexpected changes to linker source")
		}

		_, err = format.Source([]byte(code))
		if err != nil {
			t.Fatal(err)
		}

		_, err = patchTables([]byte(code))
		if err == nil {
			t.Fatal("accepted a second overlay")
		}
	}
}

func TestRejectChangedTables(t *testing.T) {
	source := linkerSourceFile(t)

	cases := []changedTableCase{
		{"syntax", "package ld", "package {"},
		{"package", "package ld", "package other"},
		{"receiver", "func (state *pclntab) generateFuncnametab", "func (state *other) generateFuncnametab"},
		{"offset", "nameOffsets[s] = uint32(size)", "nameOffsets[s] = uint32(size + 1)"},
		{"terminator", "len(ctxt.loader.SymName(s)) + 1", "len(ctxt.loader.SymName(s)) + 2"},
		{"extra size", "var size int64\n\twalkFuncs", "var size int64\n\tsize++\n\twalkFuncs"},
		{"writer", "symtab.AddCStringAt(int64(off)", "symtab.AddCStringAt(int64(off+1)"},
		{"range", "s, off := range nameOffsets", "off, s := range nameOffsets"},
		{"guard", "ok := fileOffsets[filename]; !ok", "ok := fileOffsets[filename]; ok"},
		{"duplicate", "filename := cu.FileTable[i]", "filename := cu.FileTable[i]; _ = expandFile(filename)"},
		{"table size", `"runtime.filetab", fileSize,`, `"runtime.filetab", fileSize+1,`},
		{"missing", "sb.AddStringAt(int64(loc), expandFile(filename))", "sb.AddStringAt(int64(loc), filename)"},
		{"nested", "state.generatePctab(ctxt, funcs)", "if false { state.generatePctab(ctxt, funcs) }"},
		{"second call", "state.generatePctab(ctxt, funcs)", "state.generatePctab(ctxt, funcs); state.generatePctab(ctxt, funcs)"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input := strings.Replace(source, test.before, test.after, 1)
			if input == source {
				t.Fatal("test did not modify the linker")
			}

			code, err := patchTables([]byte(input))
			if err == nil || code != "" {
				t.Fatal("accepted incompatible linker")
			}
		})
	}
}

func linkerSourceFile(t *testing.T) string {
	t.Helper()

	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(strings.TrimSpace(string(root)), "src", "cmd", "link", "internal", "ld", "pcln.go")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	code, err := format.Source(data)
	if err != nil {
		t.Fatal(err)
	}

	return string(code)
}
