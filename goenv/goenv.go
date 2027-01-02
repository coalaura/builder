// Package goenv prepares reproducible Go build settings.
package goenv

import (
	"go/version"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	defaultExperiments                = "runtimefreegc,newinliner,mapsplitgroup,runtimesecret"
	darwinNoteCommandSize             = 40
	windowsRaceSynchronizationLibrary = "-lapi-ms-win-core-synch-l1-2-0"
)

// Options describes the target and build characteristics.
type Options struct {
	Tags            []string
	Experiments     []string // Ordered overrides; nil inherits GOEXPERIMENT.
	OS              string
	Arch            string
	Libc            string // Linux libc: "musl", "gnu", or empty to select by link mode.
	Cwd             string
	MetadataEntries int
	CGO             bool
	Race            bool
	GUI             bool
	Optimize        bool
	Dynamic         bool
	Minify          bool
}

// Config contains environment overrides and command flags for a Go build.
type Config struct {
	BuildFlags []string
	LDFlags    string
	Libc       string
	Mode       string
	Env        map[string]string
}

var zigTargets = map[string]string{
	"linux/amd64":   "x86_64-linux-musl",
	"linux/arm64":   "aarch64-linux-musl",
	"windows/amd64": "x86_64-windows-gnu",
	"windows/arm64": "aarch64-windows-gnu",
	"darwin/amd64":  "x86_64-macos-none",
	"darwin/arm64":  "aarch64-macos-none",
}

var cleanEnvironmentKeys = []string{
	"GO386",
	"GOAMD64",
	"GOARM",
	"GOARM64",
	"GOLOONG64",
	"GOMIPS",
	"GOMIPS64",
	"GOPPC64",
	"GORISCV64",
	"GOWASM",
	"GOFLAGS",
	"CC",
	"CXX",
	"CGO_CPPFLAGS",
	"CGO_CFLAGS",
	"CGO_CXXFLAGS",
	"CGO_FFLAGS",
	"CGO_LDFLAGS",
}

// Summary describes the build mode, CPU level and applicable target libc.
func (config Config) Summary() string {
	summary := "mode: " + config.Mode

	level := config.Env["GO"+strings.ToUpper(config.Env["GOARCH"])]
	if level != "" {
		summary += "; cpu: " + level
	}

	if config.Libc != "" {
		summary += "; libc: " + config.Libc
	}

	return summary
}

// Prepare returns all environment overrides and flags needed for a build.
// An empty environment value means that an inherited variable must be removed.
func Prepare(options Options) Config {
	// The default presets need no host detection or user input validation.
	config, _ := PrepareWithTuning(options, Tuning{})

	return config
}

// PrepareWithTuning validates CPU overrides and prepares a build like Prepare.
func PrepareWithTuning(options Options, tuning Tuning) (Config, error) {
	targetOS := options.OS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}

	arch := options.Arch
	if arch == "" {
		arch = runtime.GOARCH
	}

	err := tuning.ValidateCPU(targetOS, arch)
	if err != nil {
		return Config{}, err
	}

	env := make(map[string]string, len(cleanEnvironmentKeys)+5)

	for _, key := range cleanEnvironmentKeys {
		env[key] = ""
	}

	env["GOENV"] = "off"
	env["GOOS"] = targetOS
	env["GOARCH"] = arch

	buildFlags := []string{"-trimpath", "-buildvcs=false"}

	tags := uniqueCSV(strings.Join(options.Tags, ","))

	ldflags := "-s -w"

	if options.GUI && targetOS == "windows" {
		ldflags += " -H windowsgui"
	}

	if options.CGO {
		env["CGO_ENABLED"] = "1"
	} else {
		env["CGO_ENABLED"] = "0"

		tags = uniqueCSV(strings.Join(tags, ","), "netgo,osusergo")
	}

	if len(tags) > 0 {
		buildFlags = append(buildFlags, "-tags", strings.Join(tags, ","))
	}

	level := tuning.cpuLevel(arch, options.Optimize)
	if level != "" {
		env["GO"+strings.ToUpper(arch)] = level
	}

	env["GOEXPERIMENT"] = Experiments("", options.Experiments)

	var libc string

	mode := "pure"

	if options.CGO {
		mode = "cgo"

		if options.Dynamic {
			mode += ",dyn"
		} else if targetOS == "linux" || targetOS == "windows" {
			mode += ",static"
		}

		if targetOS == "linux" {
			libc = resolveLibc(options.Libc, options.Dynamic)
		}
	}

	switch {
	case tuning.Native:
		mode += ",native"
	case tuning.CPU != "":
		mode += ",explicit"
	case options.Optimize:
		mode += ",opt"
	default:
		mode += ",compat"
	}

	if options.Minify {
		mode += ",min"
	}

	if options.CGO {
		configureCGO(env, &ldflags, options, targetOS, arch, level)
	}

	if tuning.Aggressive {
		// Only Linux executables consistently use an external ELF linker.
		verifiedLibc := libc == "musl" || libc == "gnu" && options.Dynamic
		if verifiedLibc && SupportsCGO(targetOS, arch) {
			configureAggressive(env, options.Dynamic)

			mode += ",aggr"
		} else {
			mode += ",aggr-off"
		}
	}

	if options.MetadataEntries > 0 && options.CGO && targetOS == "darwin" {
		headerPadding := int64(options.MetadataEntries) * darwinNoteCommandSize

		ldflags += " -extldflags=-Wl,-headerpad," + strconv.FormatInt(headerPadding, 16)
	}

	return Config{
		Env:        env,
		BuildFlags: buildFlags,
		LDFlags:    ldflags,
		Libc:       libc,
		Mode:       mode,
	}, nil
}

// SupportsCGO reports whether CGO builds can target the OS and architecture.
func SupportsCGO(targetOS, arch string) bool {
	_, supported := zigTargets[targetOS+"/"+arch]

	return supported
}

// Experiments applies the selected Go release's defaults before user overrides.
// An empty release uses Builder's current defaults. Nil overrides inherit GOEXPERIMENT.
func Experiments(release string, overrides []string) string {
	defaults := defaultExperiments

	switch version.Lang(release) {
	case "go1.25":
		defaults = "newinliner"
	case "go1.26":
		defaults = "runtimefreegc,newinliner,runtimesecret"
	}

	if overrides == nil {
		overrides = []string{os.Getenv("GOEXPERIMENT")}
	}

	if len(overrides) == 0 || len(overrides) == 1 && overrides[0] == "" {
		return defaults
	}

	// Go applies tokens from left to right, including negations and none resets.
	size := len(defaults)

	for _, group := range overrides {
		size += len(group) + 1
	}

	var experiments strings.Builder

	experiments.Grow(size)
	experiments.WriteString(defaults)

	for _, group := range overrides {
		for value := range strings.SplitSeq(group, ",") {
			value = strings.TrimSpace(value)
			if value != "" {
				experiments.WriteByte(',')
				experiments.WriteString(value)
			}
		}
	}

	return experiments.String()
}

func configureCGO(env map[string]string, ldflags *string, options Options, targetOS, arch, level string) {
	externalLink := targetOS == "linux"

	externalLinkerFlags := make([]string, 0, 2)

	if !options.Dynamic && (targetOS == "linux" || targetOS == "windows") {
		externalLink = true

		externalLinkerFlags = append(externalLinkerFlags, "-static")
	} else if options.Dynamic && targetOS == "linux" {
		// Zig defaults musl executables to static linking without an explicit override.
		externalLinkerFlags = append(externalLinkerFlags, "-dynamic")
	}

	if options.Race && targetOS == "windows" && arch == "amd64" {
		externalLink = true

		externalLinkerFlags = append(externalLinkerFlags, windowsRaceSynchronizationLibrary)
	}

	if externalLink {
		*ldflags += " -linkmode external"
	}

	if len(externalLinkerFlags) != 0 {
		*ldflags += ` "-extldflags=` + strings.Join(externalLinkerFlags, " ") + `"`
	}

	env["CC"] = "zig cc"
	env["CXX"] = "zig c++"

	zigTarget := resolveZigTarget(targetOS, arch, options.Libc, options.Dynamic)

	if zigTarget != "" {
		env["CC"] += " -target " + zigTarget
		env["CXX"] += " -target " + zigTarget
	}

	// Zig treats -mtune=native as another CPU selection, not a tuning-only
	// option. Keep a single explicit CPU on the compiler and linker drivers.
	archFlag := zigCPUFlag(arch, level)
	if archFlag != "" {
		env["CC"] += " " + archFlag
		env["CXX"] += " " + archFlag
	}

	if targetOS == "darwin" && runtime.GOOS != "darwin" {
		cwd := options.Cwd
		if cwd == "" {
			cwd, _ = os.Getwd()
		}

		home, _ := os.UserHomeDir()

		sdk := discoverMacOSSDK(cwd, home, os.Getenv("PATH"), os.Getenv("SDKROOT"), runtime.GOOS)

		if sdk != "" {
			env["CC"] = appendSDKFlags(env["CC"], sdk)
			env["CXX"] = appendSDKFlags(env["CXX"], sdk)
		}
	}

	optimizationFlag := "-O3"

	if options.Minify {
		optimizationFlag = "-Os"
	}

	cflags := "-g0 " + optimizationFlag + " -ffunction-sections -fdata-sections"

	env["CGO_CFLAGS"] = cflags
	env["CGO_CXXFLAGS"] = cflags

	if targetOS == "darwin" {
		env["CGO_LDFLAGS"] = "-Wl,-dead_strip"
	} else {
		env["CGO_LDFLAGS"] = "-Wl,--gc-sections"
	}
}

func configureAggressive(env map[string]string, dynamic bool) {
	// CGO links intermediate objects as well as the final executable. Both
	// stages need a linker that understands the compiler's LLVM bitcode.
	flags := " -flto=thin -fno-semantic-interposition"

	if dynamic {
		flags += " -fno-plt"
	}

	env["CGO_CFLAGS"] += flags
	env["CGO_CXXFLAGS"] += flags
	env["CGO_LDFLAGS"] += " -flto=thin"
}

func resolveZigTarget(targetOS, arch, libc string, dynamic bool) string {
	target := zigTargets[targetOS+"/"+arch]
	if targetOS != "linux" || target == "" {
		return target
	}

	return strings.TrimSuffix(target, "musl") + resolveLibc(libc, dynamic)
}

func resolveLibc(libc string, dynamic bool) string {
	if libc != "" {
		return libc
	}

	if dynamic {
		return "gnu"
	}

	return "musl"
}

func appendSDKFlags(command, sdk string) string {
	// Zig prefixes absolute library and framework search paths with the sysroot.
	arguments := [...]string{
		"--sysroot",
		sdk,
		"-L/usr/lib",
		"-F/System/Library/Frameworks",
	}

	quotedArguments := [len(arguments)]string{}

	for index, argument := range arguments {
		quoted, valid := quoteCompilerArgument(argument)
		if !valid {
			return command
		}

		quotedArguments[index] = quoted
	}

	var result strings.Builder

	result.Grow(len(command) + len(sdk) + 64)

	result.WriteString(command)

	for _, argument := range quotedArguments {
		result.WriteByte(' ')
		result.WriteString(argument)
	}

	return result.String()
}

func quoteCompilerArgument(argument string) (string, bool) {
	hasSpace := strings.ContainsAny(argument, " \t\n\r")
	hasSingleQuote := strings.ContainsRune(argument, '\'')
	hasDoubleQuote := strings.ContainsRune(argument, '"')

	if !hasSpace && !hasSingleQuote && !hasDoubleQuote {
		return argument, true
	}

	if !hasSingleQuote {
		return "'" + argument + "'", true
	}

	if !hasDoubleQuote {
		return "\"" + argument + "\"", true
	}

	return "", false
}

func uniqueCSV(values ...string) []string {
	result := make([]string, 0)
	seen := make(map[string]bool)

	for _, value := range values {
		for item := range strings.SplitSeq(value, ",") {
			item = strings.TrimSpace(item)
			if item != "" && !seen[item] {
				seen[item] = true

				result = append(result, item)
			}
		}

	}

	return result
}
