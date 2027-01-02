package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/coalaura/plain/minimal"
	"github.com/urfave/cli/v3"
)

var Version = "dev"

var log = minimal.New()

func main() {
	err := NewCLI().Run(context.Background(), os.Args)
	if err == nil {
		return
	}

	status, ok := errors.AsType[cli.ExitCoder](err)
	if ok {
		if status.Error() != "" {
			log.Errorf("%s\n", status.Error())
		}

		os.Exit(status.ExitCode())
	}

	log.Errorf("%s\n", err)

	os.Exit(1)
}

func NewCLI() *cli.Command {
	return &cli.Command{
		Name:           "builder",
		Version:        Version,
		Usage:          "build, run, test and benchmark projects",
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Commands: []*cli.Command{
			NewSetupSubcommand(),
			NewSubcommand("build", "build a project", []string{"go", "js"}, true),
			NewSubcommand("run", "run a project", []string{"go", "js", "php"}, false),
			NewSubcommand("test", "test a project", []string{"go", "js"}, false),
			NewSubcommand("bench", "benchmark a project", []string{"go", "js"}, false),
			NewSignSubcommand(),
			NewVerifySubcommand(),

			newGoToolCommand(),

			// big time darwin tomfoolery
			newDarwinCompilerCommand(),
		},
	}
}

func NewSubcommand(name, usage string, languages []string, allowOS bool) *cli.Command {
	parts := []string{"[language]"}

	if allowOS {
		parts = append(parts, "[os]")
	}

	parts = append(
		parts,
		"[--pace]", "[--no-pace]",
		"[--cgo]", "[--pure]",
		"[--include dir]...",
		"[--dyn]", "[--stat]",
		"[--musl]", "[--gnu]",
		"[--compat | --opt | --native]", "[--cpu level]", "[--aggressive]",
		"[--min]", "[--no-min]",
		"[--gen]", "[--no-gen]",
		"[--debug]",
	)

	if name == "build" {
		parts = append(parts, "[--arch arch]", "[--obfuscate[=map.json]]", "[--out name]", "[--meta key=value]...", "[--sign key-file]", "[--sign-chain file-or-url]...", "[--passphrase value]")
	}

	if name == "build" || name == "run" {
		parts = append(parts, "[--gui]")
	}

	parts = append(parts, "[--pkg path]", "[go flags...]", "[target]", "[-- arguments...]")

	argsUsage := strings.Join(parts, " ")

	return &cli.Command{
		Name:            name,
		Usage:           usage,
		Description:     "Go CPU presets: --compat (amd64 v1, arm64 v8.0), --opt (default: v3, v8.1 with LSE), --native (host only). --cpu overrides --compat or --opt with v1-v4 or v8.0-v8.9/v9.0-v9.5. --aggressive enables extra Linux CGO optimizations independently of CPU selection.",
		ArgsUsage:       argsUsage,
		SkipFlagParsing: true,
		Action: func(_ context.Context, cmd *cli.Command) error {
			args := cmd.Args().Slice()
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cli.ShowSubcommandHelp(cmd)
			}

			req, err := parseRequest(name, args, languages, allowOS)
			if err != nil {
				return err
			}

			return ExecuteRequest(req)
		},
	}
}
