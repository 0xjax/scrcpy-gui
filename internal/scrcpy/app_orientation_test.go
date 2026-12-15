package scrcpy

import "testing"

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
