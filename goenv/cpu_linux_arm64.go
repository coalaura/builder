package goenv

import "golang.org/x/sys/unix"

// Linux arm64 UAPI: AT_HWCAP and asm/hwcap.h.
const (
	atHWCAP     = 16
	hwcapUSCAT  = 1 << 25
	hwcapILRCPC = 1 << 26
	hwcapFLAGM  = 1 << 27
	hwcapPACA   = 1 << 30
	hwcapPACG   = 1 << 31
)

func arm64Capabilities() (pauth, extensions bool) {
	entries, err := unix.Auxv()
	if err != nil {
		return false, false
	}

	for _, entry := range entries {
		if entry[0] == atHWCAP {
			pointerAuth := uintptr(hwcapPACA | hwcapPACG)
			additional := uintptr(hwcapUSCAT | hwcapILRCPC | hwcapFLAGM)

			return entry[1]&pointerAuth == pointerAuth, entry[1]&additional == additional
		}
	}

	return false, false
}
