//go:build !arm64 || (!linux && !darwin)

package goenv

func arm64Capabilities() (pauth, extensions bool) {
	return false, false
}
