//go:build !windows

package scrcpy

// TryGetSafeFlexBounds returns unavailable on non-Windows hosts.
func TryGetSafeFlexBounds() (maxW, maxH int, scale float64, ok bool) {
	return 0, 0, 1.0, false
}
