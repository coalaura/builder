package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/coalaura/builder/goenv"
)

func prepareGo(req *Request) (goenv.Config, error) {
	isRace := goBoolFlagEnabled(req.GoFlags, "race")

	if isRace && !req.CGO {
		log.Warnf("[%s] enabling cgo for -race\n", req.GoExecutable())

		req.CGO = true
	}

	includeFlags, err := cgoIncludeFlags(req)
	if err != nil {
		return goenv.Config{}, err
	}

	config, err := goenv.PrepareWithTuning(goenv.Options{
		CGO:             req.CGO,
		OS:              req.TargetOS,
		Arch:            req.TargetArch,
		Libc:            req.Libc,
		Race:            isRace,
		GUI:             req.GUI,
		Optimize:        !req.Compatible,
		Dynamic:         req.Dynamic,
		Minify:          req.Minify,
		MetadataEntries: len(req.Metadata),
		Cwd:             req.Cwd,
	}, req.Tuning)

	if err != nil {
		return goenv.Config{}, err
	}

	if req.Tuning.Aggressive && req.CGO && req.TargetOS == "linux" {
		for _, flag := range parseGoFlags(req.GoFlags) {
			switch flag.Name {
			case "buildmode":
				if flag.Value != "default" && flag.Value != "exe" && flag.Value != "pie" {
					return goenv.Config{}, fmt.Errorf("--aggressive requires an executable build mode")
				}
			case "ldflags":
				if requestsInternalLink(flag.Value) {
					return goenv.Config{}, fmt.Errorf("--aggressive requires external linking")
				}
			}
		}
	}

	config.Env["CGO_CPPFLAGS"] = includeFlags

	err = wrapDarwinCompilers(config.Env)
	if err != nil {
		return goenv.Config{}, err
	}

	return config, nil
}

func requestsInternalLink(flags string) bool {
	if isQualifiedToolFlag(flags) {
		_, flags, _ = strings.Cut(flags, "=")
	}

	var linkMode bool

	for field := range strings.FieldsSeq(flags) {
		field = strings.Trim(field, `"'`)
		if field == "-linkmode=internal" || linkMode && field == "internal" {
			return true
		}

		linkMode = field == "-linkmode"
	}

	return false
}

func goBoolFlagEnabled(args []string, name string) bool {
	var enabled bool

	for _, flag := range parseGoFlags(args) {
		if flag.Name != name {
			continue
		}

		if !flag.Joined {
			enabled = true

			continue
		}

		value, err := strconv.ParseBool(flag.Value)
		if err != nil {
			continue
		}

		enabled = value
	}

	return enabled
}
