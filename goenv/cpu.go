package goenv

import (
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/sys/cpu"
)

// Tuning controls optional CPU and compiler settings for PrepareWithTuning.
// Native and CPU each override Options.Optimize and are mutually exclusive.
type Tuning struct {
	CPU        string // Go architecture level, e.g. v3 or v8.1.
	Native     bool   // Detect a level on the host; disallow cross-compilation.
	Aggressive bool   // Extra optimizations for externally linked Linux CGO executables.
}

// ValidateCPU checks a CPU selection against a resolved target before building.
func (tuning Tuning) ValidateCPU(targetOS, arch string) error {
	if tuning.Native {
		if tuning.CPU != "" {
			return fmt.Errorf("--native and --cpu cannot be used together")
		}

		if targetOS != runtime.GOOS || arch != runtime.GOARCH {
			return fmt.Errorf("--native cannot cross-compile from %s/%s to %s/%s", runtime.GOOS, runtime.GOARCH, targetOS, arch)
		}

		if arch != "amd64" && arch != "arm64" {
			return fmt.Errorf("--native is not supported on %s", arch)
		}
	}

	level := tuning.CPU
	if level == "" {
		return nil
	}

	switch arch {
	case "amd64":
		if len(level) != 2 || level < "v1" || level > "v4" {
			return fmt.Errorf("invalid --cpu %q for amd64 (expected v1-v4)", level)
		}
	case "arm64":
		validV8 := strings.HasPrefix(level, "v8.") && level >= "v8.0" && level <= "v8.9"
		validV9 := strings.HasPrefix(level, "v9.") && level >= "v9.0" && level <= "v9.5"

		if len(level) != 4 || !validV8 && !validV9 {
			return fmt.Errorf("invalid --cpu %q for arm64 (expected v8.0-v8.9 or v9.0-v9.5)", level)
		}
	default:
		return fmt.Errorf("--cpu is not supported on %s", arch)
	}

	return nil
}

func (tuning Tuning) cpuLevel(arch string, optimize bool) string {
	if tuning.CPU != "" {
		return tuning.CPU
	}

	switch arch {
	case "amd64":
		if tuning.Native {
			return nativeAMD64()
		}

		if optimize {
			return "v3"
		}

		return "v1"
	case "arm64":
		if tuning.Native {
			return nativeARM64()
		}

		if optimize {
			return "v8.1"
		}

		return "v8.0"
	default:
		return ""
	}
}

func nativeAMD64() string {
	// Match the cumulative GOAMD64 startup checks. x/sys also checks OS
	// support for saving the AVX and AVX-512 register state.
	features := &cpu.X86

	sse := features.HasSSE3 && features.HasSSSE3 && features.HasSSE41 && features.HasSSE42
	if !sse || !features.HasCX16 || !features.HasLAHF || !features.HasPOPCNT {
		return "v1"
	}

	avx := features.HasOSXSAVE && features.HasAVX && features.HasAVX2 && features.HasF16C && features.HasFMA
	if !avx || !features.HasBMI1 || !features.HasBMI2 || !features.HasLZCNT || !features.HasMOVBE {
		return "v2"
	}

	if !features.HasAVX512F || !features.HasAVX512BW || !features.HasAVX512CD || !features.HasAVX512DQ || !features.HasAVX512VL {
		return "v3"
	}

	return "v4"
}

func nativeARM64() string {
	features := &cpu.ARM64

	if !features.HasATOMICS || !features.HasCRC32 || !features.HasASIMDRDM {
		return "v8.0"
	}

	if !features.HasDCPOP {
		return "v8.1"
	}

	if !features.HasJSCVT || !features.HasFCMA || !features.HasLRCPC {
		return "v8.2"
	}

	// Zig also enables pointer authentication at v8.3. Check OS capabilities
	// missing from x/sys/cpu rather than inferring them from a CPU model.
	pauth, extensions := arm64Capabilities()
	if !pauth {
		return "v8.2"
	}

	if !extensions || !features.HasASIMDDP || !features.HasDIT {
		return "v8.3"
	}

	// Later levels enable features such as SPECRES without a portable check.
	return "v8.4"
}

func zigCPUFlag(arch, level string) string {
	switch arch {
	case "amd64":
		if level == "v1" {
			return "-march=x86_64"
		}

		return "-march=x86_64_" + level
	case "arm64":
		version := strings.TrimSuffix(level, ".0")

		return "-mcpu=generic+" + strings.Replace(version, ".", "_", 1) + "a"
	default:
		return ""
	}
}
