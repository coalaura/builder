package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/coalaura/builder/goenv"
	"github.com/coalaura/builder/obfuscate"
	"github.com/urfave/cli/v3"
)

const goToolCommand = "_go-tool"

func newGoToolCommand() *cli.Command {
	return &cli.Command{
		Name:            goToolCommand,
		Hidden:          true,
		SkipFlagParsing: true,
		Action: func(_ context.Context, command *cli.Command) error {
			args := command.Args().Slice()
			if len(args) < 2 {
				return fmt.Errorf("expected linker and Go tool")
			}

			linker := args[0]
			tool := args[1]
			args = args[2:]

			if strings.TrimSuffix(filepath.Base(tool), ".exe") == "link" {
				if len(args) == 1 && args[0] == "-V=full" {
					version, err := obfuscate.Version(linker)
					if err != nil {
						return err
					}

					fmt.Println(version)

					return nil
				}

				tool = linker
			}

			return RunProcess(false, "", nil, tool, args...)
		},
	}
}

func validateObfuscation(req *Request) error {
	if req.Language != "go" {
		return fmt.Errorf("--obfuscate is only supported for Go builds")
	}

	flagGroups := [][]string{req.GoFlags, req.Forward}

	for _, args := range flagGroups {
		for _, flag := range parseGoFlags(args) {
			switch strings.TrimPrefix(flag.Name, "-") {
			case "toolexec", "o":
				return fmt.Errorf("--obfuscate cannot be used with a forwarded -%s flag", strings.TrimPrefix(flag.Name, "-"))
			case "buildmode":
				if flag.Value != "default" && flag.Value != "exe" && flag.Value != "pie" {
					return fmt.Errorf("--obfuscate requires an executable build mode")
				}
			}
		}
	}

	return nil
}

func buildObfuscated(req *Request, output string, env map[string]string, build func(string, ...string) error) error {
	builder, err := os.Executable()
	if err != nil {
		return err
	}

	builder, err = quoteCompilerExecutable(builder)
	if err != nil {
		return err
	}

	flag := "-toolexec=" + builder + " " + goToolCommand + " "

	if req.Debug {
		return build(output, flag+"<linker>")
	}

	if req.NameMap != "" {
		path, err := filepath.Abs(req.NameMap)
		if err != nil {
			return err
		}

		if path == filepath.Clean(output) {
			return fmt.Errorf("name map and executable must have different paths")
		}

		_, err = os.Lstat(path)
		if err == nil {
			return fmt.Errorf("name map already exists: %s", path)
		}

		if !os.IsNotExist(err) {
			return err
		}
	}

	directory, err := os.MkdirTemp("", "builder-link-*")
	if err != nil {
		return err
	}

	defer os.RemoveAll(directory)

	directory, err = filepath.Abs(directory)
	if err != nil {
		return err
	}

	linker, release, err := obfuscate.PrepareLinker(req.GoExecutable(), req.Project, directory)
	if err != nil {
		return err
	}

	env["GOEXPERIMENT"] = goenv.Experiments(release, nil)

	linker, err = quoteCompilerExecutable(linker)
	if err != nil {
		return err
	}

	// Go can skip linking when the destination is up to date. A fresh
	// output forces a new map while retaining the package build cache.
	parent := filepath.Dir(output)

	err = os.MkdirAll(parent, 0755)
	if err != nil {
		return err
	}

	stage, err := os.MkdirTemp(parent, ".builder-*")
	if err != nil {
		return err
	}

	defer os.RemoveAll(stage)

	path := filepath.Join(stage, filepath.Base(output))

	err = build(path, flag+linker)
	if err != nil {
		return err
	}

	err = obfuscate.SaveMap(directory, req.NameMap)
	if err != nil {
		return err
	}

	err = os.Rename(path, output)
	if err != nil && req.NameMap != "" {
		os.Remove(req.NameMap)
	}

	return err
}
