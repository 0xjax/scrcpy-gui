//go:build !windows

package scrcpy

// AppAudioState describes the Windows per-application WASAPI mixer state for matching process IDs.
type AppAudioState struct {
	Found     bool
	VolumePct int
	Muted     bool
}

// QueryProcessAudioState inspects per-app render audio sessions (Windows only).
func QueryProcessAudioState([]int) AppAudioState {
	return AppAudioState{}
}

// SetProcessAudioVolume sets per-application volume and mute state (Windows only).
func SetProcessAudioVolume([]int, int, bool) bool {
	return false
}

// ProbeWASAPISessionEnumeration performs a read-only audio session enumeration probe (Windows only).
func ProbeWASAPISessionEnumeration() error {
	return nil
}
