package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type obfuscationNames struct {
	Functions map[string]string
	Files     map[string]string
}

func TestObfuscateFlags(t *testing.T) {
	cases := [][]string{
		{"js", "--obfuscate"},
		{"go", "--obfuscate="},
		{"go", "--obfuscate", "-toolexec=other"},
		{"go", "--obfuscate", "--", "-toolexec", "other"},
		{"go", "--obfuscate", "-buildmode=archive"},
	}

	for _, args := range cases {
		_, err := parseRequest("build", args, []string{"go", "js"}, true)
		if err == nil || !strings.Contains(err.Error(), "--obfuscate") {
			t.Errorf("expected obfuscation error for %v, got %v", args, err)
		}
	}
}

// Exercise the native loader, C callback and map on each supported host.
func TestObfuscateCGO(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Zig and a native Go linker build")
	}

	_, err := exec.LookPath("zig")
	if err != nil {
		t.Skip("zig not installed")
	}

	builder := filepath.Join(t.TempDir(), "test builder.exe")

	run := func(t *testing.T, name string, args ...string) string {
		t.Helper()

		output, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, output)
		}

		return strings.TrimSpace(string(output))
	}

	run(t, "go", "build", "-o", builder, ".")

	compilers := []string{"go", "pace"}

	for _, compiler := range compilers {
		t.Run(compiler, func(t *testing.T) {
			flag := "--no-pace"

			if compiler == "pace" {
				_, err := exec.LookPath(compiler)
				if err != nil {
					t.Skip("pace not installed")
				}

				flag = "--pace"
			}

			output := filepath.Join(t.TempDir(), "probe.exe")
			path := output + ".json"

			// An up-to-date destination must still produce a fresh name map.
			run(t, builder, "build", "go", "--cgo", flag, "--no-gen", "--compat", "--pkg", "./testdata/obfuscate", "--out", output, "--obfuscate", ".")

			run(t, builder, "build", "go", "--cgo", flag, "--no-gen", "--compat", "--pkg", "./testdata/obfuscate", "--out", output, "--obfuscate="+path, ".")

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			var names obfuscationNames

			err = json.Unmarshal(data, &names)
			if err != nil {
				t.Fatal(err)
			}

			function, file, ok := strings.Cut(run(t, output), " ")
			if !ok || function == "main.probe" || names.Functions[function] != "main.probe" || !strings.HasSuffix(names.Files[file], "/testdata/obfuscate/main.go") {
				t.Fatalf("cannot restore frame %q %q", function, file)
			}
		})
	}
}
