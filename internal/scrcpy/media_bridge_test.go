package scrcpy

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestParseMediaStateLineActive(t *testing.T) {
	line := `MEDIA:{"active":true,"package":"com.luna.music","appName":"汽水音乐","state":"playing","title":"清醒时喝碎钻石","artist":"Kerous, 秋成","album":"清醒时喝碎钻石","durationMs":118928,"positionMs":71517,"speed":1.0,"actions":822,"artHash":"2c69196a-16283"}`
	st, ok := ParseMediaStateLine(line)
	if !ok {
		t.Fatal("expected valid MEDIA line")
	}
	if !st.Active || !st.IsPlaying() {
		t.Fatalf("expected active playing state, got %+v", st)
	}
	if st.Package != "com.luna.music" || st.AppName != "汽水音乐" {
		t.Fatalf("unexpected package/appName: %+v", st)
	}
	if st.Title != "清醒时喝碎钻石" || st.Artist != "Kerous, 秋成" || st.Album != "清醒时喝碎钻石" {
		t.Fatalf("unexpected metadata: %+v", st)
	}
	if st.DurationMs != 118928 || st.PositionMs != 71517 || st.ArtHash != "2c69196a-16283" {
		t.Fatalf("unexpected timeline/art: %+v", st)
	}
	if !st.CanPlay() || !st.CanPause() || !st.CanNext() || !st.CanPrev() || !st.CanSeek() || st.CanStop() {
		t.Fatalf("unexpected action capabilities for actions=%d: play=%v pause=%v next=%v prev=%v seek=%v stop=%v",
			st.Actions, st.CanPlay(), st.CanPause(), st.CanNext(), st.CanPrev(), st.CanSeek(), st.CanStop())
	}
}

func TestParseMediaStateLineInactiveAndClamping(t *testing.T) {
	st, ok := ParseMediaStateLine(`MEDIA:{"active":false}`)
	if !ok {
		t.Fatal("expected inactive MEDIA line to parse")
	}
	if st.Active || st.IsPlaying() || st.State != MediaStateNone {
		t.Fatalf("expected inactive state, got %+v", st)
	}
	if st.CanPlay() || st.CanPause() || st.CanNext() || st.CanPrev() || st.CanSeek() {
		t.Fatalf("inactive state should not advertise capabilities")
	}

	clamped, ok := ParseMediaStateLine(`MEDIA:{"active":true,"state":"paused","durationMs":10000,"positionMs":15000,"speed":0,"actions":0}`)
	if !ok {
		t.Fatal("expected clamped MEDIA line to parse")
	}
	if clamped.PositionMs != 10000 || clamped.Speed != 1.0 {
		t.Fatalf("expected clamped position and default speed, got pos=%d speed=%v", clamped.PositionMs, clamped.Speed)
	}
	if !clamped.CanPlay() || !clamped.CanPause() || !clamped.CanNext() || !clamped.CanPrev() {
		t.Fatalf("actions=0 active session should fall back to basic transport controls")
	}
	if clamped.CanSeek() {
		t.Fatalf("actions=0 should not claim seek support")
	}
}

func TestParseMediaArtworkLine(t *testing.T) {
	raw := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	line := "ART:deadbeef-6:" + base64.StdEncoding.EncodeToString(raw)
	hash, data, ok := ParseMediaArtworkLine(line)
	if !ok {
		t.Fatal("expected valid ART line")
	}
	if hash != "deadbeef-6" || !bytes.Equal(data, raw) {
		t.Fatalf("unexpected art parse result: hash=%q len=%d", hash, len(data))
	}
	if _, _, ok := ParseMediaArtworkLine("ART:badhash:!!!not-base64!!!"); ok {
		t.Fatal("expected invalid base64 ART line to fail")
	}
}

func TestFormatMediaCommandLine(t *testing.T) {
	cases := []struct {
		cmd  MediaCommand
		seek int64
		want string
		ok   bool
	}{
		{MediaCmdPlay, 0, "CMD:PLAY", true},
		{MediaCmdPause, 0, "CMD:PAUSE", true},
		{MediaCmdPlayPause, 0, "CMD:PLAY_PAUSE", true},
		{MediaCmdNext, 0, "CMD:NEXT", true},
		{MediaCmdPrev, 0, "CMD:PREV", true},
		{MediaCmdStop, 0, "CMD:STOP", true},
		{MediaCmdSeek, 42500, "CMD:SEEK:42500", true},
		{MediaCmdSeek, -100, "CMD:SEEK:0", true},
		{MediaCommand("bogus"), 0, "", false},
	}
	for _, tc := range cases {
		got, ok := FormatMediaCommandLine(tc.cmd, tc.seek)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("FormatMediaCommandLine(%q, %d) = (%q, %v), want (%q, %v)", tc.cmd, tc.seek, got, ok, tc.want, tc.ok)
		}
	}
}

func TestBuildRemoteDexExecShell(t *testing.T) {
	path := "/data/local/tmp/scrcpy-media-helper-1234-5.dex"
	cmd := buildRemoteDexExecShell(path, remoteMediaDexPrefix, "--media-watch")
	wants := []string{
		"chmod 444 " + path,
		"[ -r " + path + " ] || exit 1",
		"/data/local/tmp/scrcpy-media-helper-*.dex",
		`[ "$_f" = ` + path + ` ] || rm -f "$_f"`,
		"export CLASSPATH=" + path + "; exec app_process / IconHelper --media-watch",
	}
	for _, want := range wants {
		if !strings.Contains(cmd, want) {
			t.Fatalf("expected shell command %q to contain %q", cmd, want)
		}
	}
}
