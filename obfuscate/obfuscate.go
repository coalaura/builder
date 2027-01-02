// Package obfuscate prepares a private Go linker that shortens diagnostic names.
package obfuscate

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed names.go
var names string

//go:embed linker.go.txt
var linkerSource string

// Prepare builds a host linker in an empty, private directory owned by the caller.
// Resolve the toolchain in the project, then build outside its module and workspace.
func Prepare(executable, project, directory string) (string, error) {
	linker, _, err := PrepareLinker(executable, project, directory)

	return linker, err
}

// PrepareLinker also returns the Go release selected by the project.
func PrepareLinker(executable, project, directory string) (string, string, error) {
	cmd := exec.Command(executable, "env", "GOROOT", "GOVERSION")
	cmd.Dir = project
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOENV=off")
	cmd.Stderr = os.Stderr

	data, err := cmd.Output()
	if err != nil {
		return "", "", err
	}

	root, release, found := strings.Cut(strings.TrimSpace(string(data)), "\n")
	root = strings.TrimSuffix(root, "\r")

	if !found || !filepath.IsAbs(root) || release == "" {
		return "", "", fmt.Errorf("unsupported Go toolchain for obfuscation: %q", release)
	}

	source := filepath.Join(root, "src", "cmd", "link", "internal", "ld")

	overlay, err := prepareOverlay(source, directory)
	if err != nil {
		return "", "", fmt.Errorf("prepare %s linker: %w", release, err)
	}

	linker := filepath.Join(directory, "link")
	goTool := filepath.Join(root, "bin", "go")

	if runtime.GOOS == "windows" {
		linker += ".exe"
		goTool += ".exe"
	}

	cmd = exec.Command(goTool, "build", "-trimpath", "-overlay="+overlay, "-ldflags=-s -w", "-o", linker, "cmd/link")
	cmd.Dir = directory
	cmd.Env = append(os.Environ(),
		"GOROOT="+root, "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH,
		"GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off", "GOFLAGS=", "CGO_ENABLED=0", "GOEXPERIMENT=",
	)

	cmd.Stderr = os.Stderr

	err = cmd.Run()
	if err != nil {
		return "", "", fmt.Errorf("build obfuscating linker: %w", err)
	}

	return linker, release, nil
}

func prepareOverlay(source, directory string) (string, error) {
	data, err := os.ReadFile(filepath.Join(source, "pcln.go"))
	if err != nil {
		return "", err
	}

	code, err := patchTables(data)
	if err != nil {
		return "", err
	}

	files := map[string]string{
		"pcln.go":           code,
		"builder_names.go":  strings.Replace(names, "package obfuscate", "package ld", 1),
		"builder_linker.go": linkerSource,
	}

	replacements := make(map[string]string, len(files))

	for name, body := range files {
		path := filepath.Join(directory, name)

		err = os.WriteFile(path, []byte(body), 0600)
		if err != nil {
			return "", err
		}

		replacements[filepath.Join(source, name)] = path
	}

	data, err = json.Marshal(map[string]map[string]string{"Replace": replacements})
	if err != nil {
		return "", err
	}

	path := filepath.Join(directory, "overlay.json")

	return path, os.WriteFile(path, data, 0600)
}

// Version gives the modified linker its own Go build cache identity.
func Version(linker string) (string, error) {
	data, err := os.ReadFile(linker)
	if err != nil {
		return "", err
	}

	// Include the selected toolchain's own version and experiment suffix.
	output, err := exec.Command(linker, "-V=full").Output()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s builder=%x", strings.TrimSpace(string(output)), sha256.Sum256(data)), nil
}

// SaveMap verifies that the linker ran and optionally exports its private map.
// A failed external link must never publish a map for a nonexistent executable.
func SaveMap(directory, path string) error {
	source := filepath.Join(directory, "names.json")

	_, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("obfuscation requires a single Go executable: %w", err)
	}

	if path == "" {
		return nil
	}

	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}

	_, err = file.Write(data)
	closeErr := file.Close()

	if err == nil {
		err = closeErr
	}

	if err != nil {
		os.Remove(path)
	}

	return err
}
