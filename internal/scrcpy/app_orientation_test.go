package scrcpy

import (
	"os"
	"testing"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

func TestParseResolveActivityOrientation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want AppOrientationLock
	}{
		{
			name: "portrait_locked_1",
			raw: "priority=0 preferredOrder=0 match=0x108000\n" +
				"ActivityInfo:\n" +
				"  name=com.vivo.weather.WeatherMain\n" +
				"  screenOrientation=1 configChanges=0xd83 softInputMode=0x0\n",
			want: AppOrientPortraitLocked,
		},
		{
			name: "sensor_portrait_7",
			raw:  "ActivityInfo:\n  screenOrientation=7 configChanges=0x3\n",
			want: AppOrientPortraitLocked,
		},
		{
			name: "reverse_portrait_9",
			raw:  "screenOrientation=9",
			want: AppOrientPortraitLocked,
		},
		{
			name: "user_portrait_12",
			raw:  "ActivityInfo:\n  screenOrientation=12",
			want: AppOrientPortraitLocked,
		},
		{
			name: "landscape_locked_0",
			raw:  "ActivityInfo:\n  screenOrientation=0 configChanges=0xfb3\n",
			want: AppOrientLandscapeLocked,
		},
		{
			name: "sensor_landscape_6",
			raw:  "ActivityInfo:\n  screenOrientation=6",
			want: AppOrientLandscapeLocked,
		},
		{
			name: "reverse_landscape_8",
			raw:  "ActivityInfo:\n  screenOrientation=8",
			want: AppOrientLandscapeLocked,
		},
		{
			name: "user_landscape_11",
			raw:  "ActivityInfo:\n  screenOrientation=11",
			want: AppOrientLandscapeLocked,
		},
		{
			name: "unspecified_minus_1",
			raw:  "ActivityInfo:\n  name=com.tencent.mm.ui.LauncherUI\n  screenOrientation=-1 configChanges=0xda3\n",
			want: AppOrientFlexible,
		},
		{
			name: "behind_3",
			raw:  "ActivityInfo:\n  name=com.dragon.read.pages.splash.SplashActivity\n  screenOrientation=3 configChanges=0x40000fa3\n",
			want: AppOrientFlexible,
		},
		{
			name: "missing_field",
			raw:  "No activity found",
			want: AppOrientUnknown,
		},
	}

	for _, tc := range cases {
		if got := ParseResolveActivityOrientation(tc.raw); got != tc.want {
			t.Fatalf("%s: ParseResolveActivityOrientation = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseBatchResolveActivityOrientation(t *testing.T) {
	raw := "===PKG:com.vivo.weather===\n" +
		"priority=0 preferredOrder=0 match=0x108000\n" +
		"ActivityInfo:\n" +
		"  name=com.vivo.weather.WeatherMain\n" +
		"  screenOrientation=1 configChanges=0xd83 softInputMode=0x0\n" +
		"===PKG:Com.Google.Android.Gm===\n" +
		"ActivityInfo:\n" +
		"  name=com.google.android.gm.ConversationListActivityGmail\n" +
		"  screenOrientation=-1 configChanges=0x3 softInputMode=0x13\n" +
		"===PKG:com.example.missing===\n" +
		"No activity found\n" +
		"===PKG:com.example.land===\n" +
		"ActivityInfo:\n" +
		"  screenOrientation=6\n"

	got := ParseBatchResolveActivityOrientation(raw)
	if len(got) != 3 {
		t.Fatalf("expected 3 resolved entries, got %+v", got)
	}
	if got["com.vivo.weather"] != AppOrientPortraitLocked {
		t.Fatalf("weather lock = %v, want AppOrientPortraitLocked", got["com.vivo.weather"])
	}
	if got["com.google.android.gm"] != AppOrientFlexible {
		t.Fatalf("gmail lock = %v, want AppOrientFlexible", got["com.google.android.gm"])
	}
	if _, exists := got["com.example.missing"]; exists {
		t.Fatal("did not expect unresolved missing package in map")
	}
	if got["com.example.land"] != AppOrientLandscapeLocked {
		t.Fatalf("land lock = %v, want AppOrientLandscapeLocked", got["com.example.land"])
	}
}

func TestParseRunningActivitiesOrientations(t *testing.T) {
	dump := `ACTIVITY MANAGER ACTIVITIES (dumpsys activity activities)
Display #33 (activities from top to bottom):
  * Task{b3b18c1 #3180 type=standard A=10809:com.phoenix.read U=0 displayId=33 mode=fullscreen sz=2}
    * Hist  #1: ActivityRecord{72193432 u0 com.tencent.mm/.plugin.scanner.ui.BaseScanUI t3180 d33}
      packageName=com.tencent.mm processName=com.tencent.mm
      rootOfTask=false task=Task{b3b18c1 #3180 type=standard A=10809:com.tencent.mm U=0 displayId=33 mode=fullscreen sz=2}
      state=RESUMED delayedResume=false finishing=false
      occludesParent=true mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
    * Hist  #0: ActivityRecord{103291277 u0 com.phoenix.read/com.dragon.read.pages.splash.SplashActivity t3180 d33}
      packageName=com.phoenix.read processName=com.phoenix.read
      rootOfTask=true task=Task{b3b18c1 #3180 type=standard A=10809:com.phoenix.read U=0 displayId=33 mode=fullscreen sz=2}
      mActivityComponent=com.phoenix.read/com.dragon.read.pages.main.MainFragmentActivity
      state=RESUMED delayedResume=false finishing=false
      occludesParent=true mNoDisplay=false
      overrideOrientation=SCREEN_ORIENTATION_PORTRAIT
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
  * Task{72362ef #3186 type=standard A=10281:com.tencent.mm U=0 displayId=33 mode=fullscreen sz=1}
    * Hist  #0: ActivityRecord{11111111 u0 com.tencent.mm/.ui.LauncherUI t3186 d33}
      packageName=com.tencent.mm processName=com.tencent.mm
      rootOfTask=true task=Task{72362ef #3186 type=standard displayId=33 mode=fullscreen sz=1}
      state=PAUSED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_UNSPECIFIED
  * Task{9901 #99 type=standard displayId=33 sz=1}
    * Hist #0: ActivityRecord{22222222 u0 com.example.omitted/.MainActivity t99 d33}
      packageName=com.example.omitted
      rootOfTask=true
      state=STOPPED finishing=false mNoDisplay=false
  * Task{9902 #100 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{33333333 u0 com.example.finishing/.MainActivity t100 d0}
      packageName=com.example.finishing
      rootOfTask=true
      state=RESUMED finishing=true mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
  * Task{9903 #101 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{44444444 u0 com.example.nodisplay/.MainActivity t101 d0}
      packageName=com.example.nodisplay
      rootOfTask=true
      state=RESUMED finishing=false mNoDisplay=true
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
  * Task{9904 #102 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{55555555 u0 com.example.init/.MainActivity t102 d0}
      packageName=com.example.init
      rootOfTask=true
      state=INITIALIZING finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
  * Task{9905 #103 type=standard displayId=33 sz=1}
    * Hist #0: ActivityRecord{66666666 u0 com.example.behindoverride/.Main t103 d33}
      packageName=com.example.behindoverride
      rootOfTask=true
      state=RESUMED finishing=false mNoDisplay=false
      overrideOrientation=SCREEN_ORIENTATION_PORTRAIT
      requestedOrientation=SCREEN_ORIENTATION_BEHIND
  * Task{9906 #104 type=standard displayId=33 sz=1}
    * Hist #0: ActivityRecord{77777777 u0 com.example.behindonly/.Main t104 d33}
      packageName=com.example.behindonly
      rootOfTask=true
      state=RESUMED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_BEHIND
  * Task{9907 #105 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{88888888 u0 com.example.legacyport/.Main t105 d0}
      packageName=com.example.legacyport
      rootOfTask=true
      state=STOPPED finishing=false mNoDisplay=false
      mLastOrientation=0
      mOrientation=1
  * Task{9908 #106 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{99999999 u0 com.example.legacyflex/.Main t106 d0}
      packageName=com.example.legacyflex
      rootOfTask=true
      state=STOPPED finishing=false mNoDisplay=false
      mLastOrientation=1
      mOrientation=-1
  * Task{9909 #107 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{aaaaaaaa u0 com.example.tie/.Main t107 d0}
      packageName=com.example.tie
      rootOfTask=true
      state=RESUMED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_LANDSCAPE
  * Task{9910 #108 type=standard displayId=34 sz=1}
    * Hist #0: ActivityRecord{bbbbbbbb u0 com.example.tie/.Main t108 d34}
      packageName=com.example.tie
      rootOfTask=true
      state=STOPPED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
  * Task{9911 #109 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{cccccccc u0 com.example.stateorder/.Main t109 d0}
      packageName=com.example.stateorder
      rootOfTask=true
      state=STOPPED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_LANDSCAPE
  * Task{9912 #110 type=standard displayId=0 sz=1}
    * Hist #0: ActivityRecord{dddddddd u0 com.example.stateorder/.Main t110 d0}
      packageName=com.example.stateorder
      rootOfTask=true
      state=RESUMED finishing=false mNoDisplay=false
      requestedOrientation=SCREEN_ORIENTATION_PORTRAIT
`

	got := ParseRunningActivitiesOrientations(dump)
	if got["com.phoenix.read"] != AppOrientPortraitLocked {
		t.Fatalf("com.phoenix.read = %v, want AppOrientPortraitLocked", got["com.phoenix.read"])
	}
	if got["com.tencent.mm"] != AppOrientFlexible {
		t.Fatalf("com.tencent.mm = %v, want AppOrientFlexible (rootOfTask=false scanner must not poison root)", got["com.tencent.mm"])
	}
	if got["com.example.omitted"] != AppOrientFlexible {
		t.Fatalf("com.example.omitted = %v, want AppOrientFlexible", got["com.example.omitted"])
	}
	for _, skip := range []string{"com.example.finishing", "com.example.nodisplay", "com.example.init", "com.example.behindonly"} {
		if _, exists := got[skip]; exists {
			t.Fatalf("did not expect %s in parsed result, got %v", skip, got[skip])
		}
	}
	if got["com.example.behindoverride"] != AppOrientPortraitLocked {
		t.Fatalf("com.example.behindoverride = %v, want AppOrientPortraitLocked", got["com.example.behindoverride"])
	}
	if got["com.example.legacyport"] != AppOrientPortraitLocked {
		t.Fatalf("com.example.legacyport = %v, want AppOrientPortraitLocked", got["com.example.legacyport"])
	}
	if got["com.example.legacyflex"] != AppOrientFlexible {
		t.Fatalf("com.example.legacyflex = %v, want AppOrientFlexible (mLastOrientation must be ignored)", got["com.example.legacyflex"])
	}
	if got["com.example.tie"] != AppOrientPortraitLocked {
		t.Fatalf("com.example.tie = %v, want AppOrientPortraitLocked (virtual displayId=34 beats displayId=0)", got["com.example.tie"])
	}
	if got["com.example.stateorder"] != AppOrientPortraitLocked {
		t.Fatalf("com.example.stateorder = %v, want AppOrientPortraitLocked (RESUMED beats STOPPED)", got["com.example.stateorder"])
	}
}

func TestAppOrientationCacheRoundTrip(t *testing.T) {
	p := paths.NewForRoot(t.TempDir())

	// Missing file returns empty cache cleanly.
	empty := LoadAppOrientationCache(p)
	if len(empty.Devices) != 0 || empty.UpdatedAt != 0 {
		t.Fatalf("expected empty cache when missing, got %+v", empty)
	}

	want := AppOrientationCache{
		UpdatedAt: 1734350000,
		Devices: map[string]map[string]string{
			"V2507A|mdns:abc": {
				"com.phoenix.read": FormatOrientationLockCacheValue(AppOrientPortraitLocked),
				"com.tencent.mm":   FormatOrientationLockCacheValue(AppOrientFlexible),
			},
			"Pixel9|usb1": {
				"com.example.land": FormatOrientationLockCacheValue(AppOrientLandscapeLocked),
			},
		},
	}
	if err := SaveAppOrientationCache(p, want); err != nil {
		t.Fatalf("SaveAppOrientationCache failed: %v", err)
	}
	got := LoadAppOrientationCache(p)
	if got.UpdatedAt != want.UpdatedAt {
		t.Fatalf("UpdatedAt = %d, want %d", got.UpdatedAt, want.UpdatedAt)
	}
	if ParseOrientationLockCacheValue(got.Devices["V2507A|mdns:abc"]["com.phoenix.read"]) != AppOrientPortraitLocked {
		t.Fatalf("unexpected cached Hongguo lock: %+v", got.Devices)
	}
	if ParseOrientationLockCacheValue(got.Devices["V2507A|mdns:abc"]["com.tencent.mm"]) != AppOrientFlexible {
		t.Fatalf("unexpected cached WeChat lock: %+v", got.Devices)
	}
	if ParseOrientationLockCacheValue(got.Devices["Pixel9|usb1"]["com.example.land"]) != AppOrientLandscapeLocked {
		t.Fatalf("unexpected cached Pixel9 lock: %+v", got.Devices)
	}

	// Corrupt JSON returns empty cache cleanly.
	if err := os.WriteFile(p.OrientationCachePath(), []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	corrupt := LoadAppOrientationCache(p)
	if len(corrupt.Devices) != 0 || corrupt.UpdatedAt != 0 {
		t.Fatalf("expected empty cache on corrupt file, got %+v", corrupt)
	}
}
