# builder

A small (opinionated) CLI for building, running, testing and benchmarking Go and JavaScript projects.

The Go build environment is also available as an importable package:

```go
import "github.com/coalaura/builder/goenv"

config := goenv.Prepare(goenv.Options{
	CGO:      true,
	OS:       "linux",
	Arch:     "amd64",
	Optimize: true,
})

// config.Env contains the complete overrides for the selected build.
// Empty values remove inherited variables.
```

For explicit tuning, use `config, err := goenv.PrepareWithTuning(options, goenv.Tuning{CPU: "v2", Aggressive: true})` or `goenv.Tuning{Native: true}`. Both functions use compatibility mode for `Options{}`; set `Optimize: true` for the CLI default.

## Install

Install the latest signed release on Linux or macOS:

```sh
curl -fsSL https://src.ws2.sh/builder/install.sh | sh
```

Or on Windows with PowerShell:

```powershell
irm https://src.ws2.sh/builder/install.ps1 | iex
```

The installers resolve the latest stable release and verify the download against that release's `SHA256SUMS`. Published binaries currently support amd64 (x86-64) only. Linux and macOS install to `/usr/local/bin` using root or `sudo`, and print the line to add to your shell profile if that directory is missing from `PATH`. Windows installs to `%USERPROFILE%\.bin` and adds it to your user and current-session `PATH`. Override the directory with `--dir DIRECTORY` (shell, for a user-writable directory without `sudo`) or `-InstallDir DIRECTORY` (PowerShell).

After installation, both installers ask `Run builder setup now? [y/N]`. Enter `y` or `yes` to run setup; an empty answer or any other response skips it. Setup is also skipped when interactive input is unavailable. You can run `builder setup` later at any time.,0

You can also download a binary directly from [GitHub Releases](https://github.com/coalaura/builder/releases/latest), verify it against `SHA256SUMS` and place it somewhere in your `PATH`.

Alternatively, clone the repository and build builder from source. Despite the name, builder is not required to build the builder (though you can [use the builder to build the builder](.github/workflows/release.yml#L29)).

```sh
git clone https://github.com/coalaura/builder.git
cd builder
go build .
```

## Usage

```sh
builder setup
builder build [language] [os] [options] [go flags...] [target]
builder run [language] [options] [go flags...] [target] [-- arguments...]
builder test [language] [options] [go flags...] [target] [-- arguments...]
builder bench [language] [options] [go flags...] [target] [-- arguments...]
builder sign binary --sign key-file [--sign-chain file-or-url]... [--passphrase value]
builder verify binary [--cert file-or-url] [--cert-chain file-or-url]...
```

Builder attempts to detect the project language when omitted. Only `build` accepts an operating system target and the `--arch` architecture option.

### Environment setup

`builder setup` checks that Go and Zig are available in `PATH` and can report their versions. For each missing tool, it shows the exact package manager command and asks for `[yN]` confirmation immediately before running it. Enter `y` or `yes` to install that tool; an empty answer or any other response cancels setup. Go and Zig are confirmed separately, so you can decline either installation and install the tool yourself instead.

Supported package managers are winget/choco on Windows, brew on macOS and apt/dnf/pacman/apk/brew on Linux. Builder checks package availability before installing and tries another supported manager if a package is unavailable. Linux system package managers require root or `sudo`; Windows installers may request administrator privileges. Existing tools are left as installed.

Setup fails if no usable package manager can provide a missing tool or if installation fails. It does not download toolchains directly or add package repositories. If an installer updates `PATH` for future terminals, open a new terminal and run `builder setup` again to finish verification.

### Build modes

- `--cgo`: enable CGO
- `--pure`: disable CGO (the default)
- `--dyn`, `--dynamic`: dynamically link CGO builds
- `--stat`, `--static`: statically link CGO builds (the default)
- `--musl`: select the musl target for Linux CGO builds
- `--gnu`: select the GNU/glibc target for Linux CGO builds
- `--compat`, `--compatible`: target amd64 v1 or arm64 v8.0
- `--opt`, `--optimize`: target amd64 v3 or arm64 v8.1 (the default)
- `--native`: detect a CPU level for the current host only
- `--cpu <level>`: override `--compat` or `--opt` with an explicit target level
- `--aggressive`: enable extra Linux CGO optimizations independently of CPU selection
- `--min`, `--minify`: minimize and compress builds
- `--no-min`, `--no-minify`: disable minification

Choose at most one option from each group: `--cgo`/`--pure`, `--dyn`/`--stat`, `--musl`/`--gnu`, `--compat`/`--opt`/`--native`, `--min`/`--no-min`. `--native` also excludes `--cpu`.

Linux CGO builds automatically select musl for static linking and GNU/glibc for dynamic linking. `--musl` and `--gnu` override that selection independently of the link mode; both require `--cgo` and a Linux Go target. The target architecture determines the corresponding Zig triple, such as `x86_64-linux-gnu` or `aarch64-linux-musl`. The `goenv` package exposes the same override through `Options.Libc`, accepting `"musl"`, `"gnu"` or an empty string for automatic selection.

```sh
builder build go linux --cgo                 # static musl (default)
builder build go linux --cgo --dyn           # dynamic glibc (default)
builder build go linux --cgo --stat --gnu    # static glibc
builder build go linux --cgo --dyn --musl    # dynamic musl
```

Native dependencies must match the selected libc. Static builds require compatible static archives; dynamic builds require the matching runtime on the destination system.

Zig's bundled glibc support requires dynamic linking. `--stat --gnu` selects the GNU target and requests static linking, but building that combination requires a separate static glibc installation/toolchain; stock Zig reports `libc of the specified target requires dynamic linking`.

Passing `-race` automatically enables CGO, even without `--cgo` or when `--pure` is specified, because Go's race detector requires it.

When cross-compiling a Darwin CGO build, builder uses an existing macOS SDK when one is available. It checks a valid `SDKROOT` first, then xmac and OSXCross layouts under the invocation directory, SDK/SDKs directories beside `bin` entries in `PATH`, xmac and OSXCross layouts under the home directory and finally common `/usr/local/osxcross` and `/opt/osxcross` prefixes on Linux. SDK discovery is optional; builder does not download an SDK and native macOS discovery remains Zig's responsibility.

For these SDK builds, the CLI adapts existing external `-L` and `-F` directories to relative paths before invoking Zig. This prevents project libraries and frameworks from being searched inside the SDK while retaining the full sysroot for system libraries, frameworks and their re-exports. The adapter is part of the CLI; standalone `goenv.Prepare` callers continue to receive direct Zig commands.

### Go performance

`build`, `run`, `test` and `bench` use the same CPU level for Go and Zig C/C++. The default requires x86-64-v3 (including AVX2, BMI2 and FMA) or Armv8.1-A (including LSE atomics, CRC32 and RDM). Use `--compat` for older hardware or `--cpu` for a known deployment target: `v1`-`v4` on amd64, `v8.0`-`v8.9` or `v9.0`-`v9.5` on arm64. Other architectures keep Go's default.

`--native` checks CPU and OS capabilities without CGO or external tools. It rejects cross-compilation and supports amd64 up to v4 and arm64 up to v8.4, falling back when features cannot be verified. Zig 0.17.1 treats `-mtune=native` as CPU selection or ignores it depending on argument order, so builder passes only the detected level.

`--aggressive` adds ThinLTO and `-fno-semantic-interposition` to externally linked Linux amd64/arm64 CGO executables with musl or dynamic glibc. Dynamic builds also use `-fno-plt`. This can speed up calls across C/C++ files at the cost of link time and memory. Build summaries show `aggr` when active or `aggr-off` when requested but unavailable. The usual `-O3` (`-Os` with `--min`) and dead-code elimination still apply.

Builder prepends `runtimefreegc,newinliner,mapsplitgroup,runtimesecret` to `GOEXPERIMENT`. Go processes your settings in order, including negations, repeated settings and `none` resets. A non-nil `Options.Experiments` replaces the inherited list of overrides.

```sh
builder build go linux --arch arm64 --cpu v8.2 --cgo --aggressive
builder bench go --native --cgo --aggressive
builder test go --cpu v2 -cpu 1,4             # Go's -cpu sets GOMAXPROCS
GOEXPERIMENT=nomapsplitgroup builder run go --compat
```

### CGO header directories

Use `--include <dir>` or `--include=<dir>` to add a header search directory. Repeat the option for multiple directories; relative paths resolve from the directory where you invoke builder. Explicit paths must exist and be directories. This option applies to Go `build`, `run`, `test` and `bench` commands and requires `--cgo` (or `-race`, which enables CGO).

With CGO enabled, builder also automatically adds existing `include/` and `includes/` directories directly under the selected project root. Explicit directories are searched first, in argument order, followed by `include/` and then `includes/`. Duplicate paths are removed. Discovery is not recursive and does not enable CGO by itself.

Builder passes absolute `-I` paths through `CGO_CPPFLAGS`, so both C and C++ compilation can find the headers even in subpackages. Paths containing spaces are supported. This CLI behavior applies to compilation, not the preceding `go generate` step; standalone `goenv.Prepare` callers do not perform directory discovery. Header directories do not add library search paths or link libraries; declare those with the appropriate `#cgo LDFLAGS` or `#cgo pkg-config` directives.

```sh
builder build go --cgo                                      # discovers include/ and includes/
builder build go --cgo --include ./vendor/mylib/headers
builder test go --cgo --include "./native headers" --include ./third_party/include
```

### Project options

- `--pace`: use PACE instead of Go for Go projects
- `--no-pace`: use Go (the default)
- `--gui`: use the Windows GUI subsystem for Go builds and runs
- `--pkg`, `--package`: select a Go package
- `--gen`, `--generate`: explicitly run `go generate ./...` (the default)
- `--no-gen`, `--no-generate`: skip `go generate ./...`
- `--out`, `--output`: override the Go build output name or path
- `--arch`: override the Go target architecture (defaults to the host architecture)
- `--obfuscate[=path]`: shorten Go function and file names and optionally save a private JSON name map (experimental)
- `--meta key=value`: embed native executable metadata; repeat for multiple entries

Common Go build and test flags can be passed directly before `--`. Builder merges `-ldflags` and `-tags` with its generated values and lets explicit Go flags override conflicting defaults.

Metadata uses `RT_RCDATA` resources on Windows, `LC_NOTE` commands on Darwin and ELF notes on Linux. It is embedded after optional compression and before signing.

```sh
builder build go linux --meta version=1.2.3 --meta commit=abc123
```

`--pace` applies to `build`, `run`, `test` and `bench`, including generation and package discovery. The `pace` executable must be available in `PATH`.

The generation options are mutually exclusive, as are `--pace` and `--no-pace`.

### Go name obfuscation (experimental)

```sh
builder build go linux --obfuscate
builder build go windows --arch arm64 --cgo --pace --obfuscate=windows-arm64.json
```

Builder uses the project's Go or PACE toolchain. It parses the linker's `pcln.go` and checks how the linker sizes and writes both name tables before applying the overlay. Compatible releases need no allowlist update. If Builder cannot identify these operations unambiguously, the build fails. Test the resulting executable and its name map when upgrading Go. Builder itself still requires the Go version in its own `go.mod`.

For obfuscated builds, Builder prepends only `newinliner` on Go 1.25 and `runtimefreegc,newinliner,runtimesecret` on Go 1.26. Go 1.27 uses the usual defaults. Your `GOEXPERIMENT` entries follow in their original order, including negations and `none`. The selected toolchain validates them.

Builder builds a private linker with a temporary overlay and selects it through `-toolexec`. The installed toolchain stays unchanged. Use one executable per build and a fresh map path. The path is relative to the invocation directory. Keep maps private and retain them alongside the matching build records.

Stack traces, profiles and runtime caller lookups use the shortened names. The map contains `functions` and `files` keyed by short name. Some runtime frames retain their original names. Strings, reflection data, native symbols and retained debug information may still reveal identifiers. Normal CGO compiler and SDK requirements apply. For reproducible Windows CGO builds, set `SOURCE_DATE_EPOCH` to a fixed Unix timestamp so Zig emits a stable PE timestamp.

### Signing

- `--sign`: sign with a combined PEM or PFX/P12 key file
- `--sign-chain`: add certificates from a local file or HTTPS URL; repeat for multiple sources
- `--passphrase`: supply the key passphrase without an interactive prompt

Builder supports Authenticode signatures for Windows, thin Mach-O signatures for Darwin and appended CMS/PKCS#7 signatures for Linux. All formats use DigiCert RFC 3161 timestamps. The standalone `builder sign` command detects the binary format automatically.

Signing chains are verified against the system trust store. Use one or more `--sign-chain` options to provide missing intermediate or root certificates. Encrypted keys prompt for their passphrase unless `--passphrase` is provided.

```sh
builder build go linux --sign certificate.pfx --sign-chain issuing.pem --sign-chain root.pem
builder sign example.exe --sign certificate.pfx --sign-chain https://example.com/issuing.pem --passphrase secret
```

### Verifying

- `--cert`: require the signing certificate to match a certificate from a local file or HTTPS URL
- `--cert-chain`: add certificates from a local file or HTTPS URL; repeat for multiple sources

The standalone `builder verify` command detects the binary format and checks for a valid RFC 3161 timestamp. With `--cert`, the signing certificate must match the supplied certificate. Without `--cert`, the signature is verified against the system trust store. Missing intermediate or root certificates can be provided with `--cert-chain`. The verified certificate chain, along with each certificate's trust level and the timestamp, is printed on success.

```sh
builder verify example.exe
builder verify example.exe --cert certificate.pem --cert-chain https://example.com/root.pem
```

### Execution

- `--debug`: print the commands that would run without executing them

```sh
builder build go --cgo --dyn --pkg ./cmd/example
builder build go linux --arch arm64
builder build go windows --output example.exe
builder build go -tags integration -ldflags "-X main.version=dev"
builder build go --pace
builder run go --pkg ./cmd/example -- banner.png
builder test go --no-generate --debug
```

## Tests

Run `go test ./...` for the configuration and argument-parsing tests. With Go and Zig available, `go test -tags integration -run TestLinuxCGOLinking -v .` builds Linux CGO executables and checks their ELF interpreters and dynamic segments. This includes the static GNU case, which requires static glibc toolchain support in addition to Zig's bundled libraries.
