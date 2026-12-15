//go:build windows

package scrcpy

import "testing"

func TestWASAPISessionEnumerationSmoke(t *testing.T) {
	if err := ProbeWASAPISessionEnumeration(); err != nil {
		t.Fatalf("ProbeWASAPISessionEnumeration failed: %v", err)
	}
	if st := QueryProcessAudioState(nil); st.Found {
		t.Fatalf("expected empty PID list to return Found=false, got %+v", st)
	}
	if st := QueryProcessAudioState([]int{0, -1}); st.Found {
		t.Fatalf("expected invalid PIDs to return Found=false, got %+v", st)
	}
}
