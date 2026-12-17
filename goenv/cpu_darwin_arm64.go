package goenv

import "golang.org/x/sys/unix"

func arm64Capabilities() (pauth, extensions bool) {
	return arm64Feature("PAuth"), arm64Feature("LSE2") && arm64Feature("LRCPC2") && arm64Feature("FlagM")
}

func arm64Feature(name string) bool {
	value, err := unix.SysctlUint32("hw.optional.arm.FEAT_" + name)

	return err == nil && value != 0
}
