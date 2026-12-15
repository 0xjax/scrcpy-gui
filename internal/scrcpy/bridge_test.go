package scrcpy

import "testing"

func TestParseDeviceQuickStateOutput(t *testing.T) {
	raw := `
BT=1
LP=0
DND=1
ROT=1
BM=0
BF=0.6492
BI=165
---BAT---
Current Battery Service state:
  AC powered: true
  USB powered: false
  Wireless powered: false
  status: 2
  level: 63
  scale: 100
---VOL---
[V] will control stream=3 (STREAM_MUSIC)
[V] will get volume
[V] Connecting to AudioService
[V] volume is 120 in range [0..150]
---AUD---
- STREAM_MUSIC:
   Muted: false
   Muted Internally: false
   Min: 0
   Max: 150
   streamVolume:120
   Devices: remote_submix(8000)
`
	got := ParseDeviceQuickStateOutput(raw)
	if !got.BluetoothEnabled || got.PowerSaverEnabled || !got.DNDEnabled || !got.AutoRotateEnabled || got.AutoBrightness {
		t.Fatalf("unexpected boolean quick state: %+v", got)
	}
	if !got.HasFloatBright || got.BrightnessPct != 65 {
		t.Fatalf("expected float brightness 65%%, got %+v", got)
	}
	if !got.BatteryKnown || got.BatteryLevel != 63 || !got.BatteryCharging {
		t.Fatalf("expected 63%% charging battery, got %+v", got)
	}
	if !got.VolumeKnown || got.VolumePct != 80 || got.VolumeIndex != 120 || got.VolumeMin != 0 || got.VolumeMax != 150 || got.VolumeMuted {
		t.Fatalf("expected 80%% (120/150) unmuted volume, got %+v", got)
	}

	legacyRaw := `
BT=0
LP=1
DND=0
ROT=0
BM=1
BF=null
BI=128
---BAT---
  status: 3
  level: 20
  scale: 100
---VOL---
[V] volume is 6 in range [0..15]
---AUD---
- STREAM_MUSIC:
   Muted: true
   Muted Internally: false
`
	legacy := ParseDeviceQuickStateOutput(legacyRaw)
	if legacy.HasFloatBright || !legacy.AutoBrightness || !legacy.PowerSaverEnabled || legacy.BrightnessPct != 50 {
		t.Fatalf("expected legacy 50%% auto brightness & power saver, got %+v", legacy)
	}
	if !legacy.BatteryKnown || legacy.BatteryLevel != 20 || legacy.BatteryCharging {
		t.Fatalf("expected 20%% discharging battery, got %+v", legacy)
	}
	if !legacy.VolumeKnown || legacy.VolumePct != 40 || legacy.VolumeIndex != 6 || legacy.VolumeMin != 0 || legacy.VolumeMax != 15 || !legacy.VolumeMuted {
		t.Fatalf("expected 40%% (6/15) muted volume, got %+v", legacy)
	}

	oemRaw := `
BI=2048
---BAT---
  level: invalid
---AUD---
- STREAM_MUSIC:
   Muted: false
   Muted Internally: true
   Min: 0 w/o perm:0
   Max: 150
   streamVolume:45
`
	oem := ParseDeviceQuickStateOutput(oemRaw)
	if oem.BrightnessPct != 50 || oem.BatteryKnown || oem.BatteryLevel != -1 {
		t.Fatalf("expected 4095-scale 50%% brightness and unknown battery, got %+v", oem)
	}
	if !oem.VolumeKnown || oem.VolumePct != 30 || oem.VolumeIndex != 45 || oem.VolumeMin != 0 || oem.VolumeMax != 150 || oem.VolumeMuted {
		t.Fatalf("expected dumpsys audio fallback 30%% (45/150) unmuted volume, got %+v", oem)
	}

	// Regression: Android dumpsys audio has NO blank line between STREAM_MUSIC and subsequent streams
	// (such as STREAM_ALARM / STREAM_NOTIFICATION muted under DND). Must stop at next `- STREAM_`.
	multiStreamRaw := `
DND=1
---VOL---
[V] volume is 120 in range [0..150]
---AUD---
  - STREAM_MUSIC:
     Muted: false
     Muted Internally: false
     Min: 0
     Max: 150
     streamVolume:120
     Devices: remote_submix(8000)
  - STREAM_ALARM:
     Muted: false
     Min: 1
     Max: 7
     streamVolume:5
  - STREAM_NOTIFICATION:
     Muted: true
     Muted Internally: true
     Min: 0
     Max: 15
     streamVolume:0
  - STREAM_DTMF:
     Muted: true
`
	multi := ParseDeviceQuickStateOutput(multiStreamRaw)
	if !multi.DNDEnabled || !multi.VolumeKnown || multi.VolumePct != 80 || multi.VolumeMuted || multi.StreamMutedFlag || !multi.AudioRemoteSubmix {
		t.Fatalf("expected unmuted 80%% STREAM_MUSIC with remote_submix despite muted STREAM_NOTIFICATION, got %+v", multi)
	}
}

func TestParseBackgroundAppsOutput(t *testing.T) {
	// 1. Recents intersected with live LRU processes: excludes dead tasks, launchers, and systemui;
	// strips :push subprocess suffix to base package.
	raw := `
---RECENTS---
  * Recent #0: Task{1234 #10 type=home A=10001:com.bbk.launcher2}
    realActivity=com.bbk.launcher2/.Launcher
  * Recent #1: Task{5678 #11 type=standard A=10123:com.tencent.mm}
    realActivity=com.tencent.mm/.ui.LauncherUI
  * Recent #2: Task{9101 #12 type=standard A=10140:tv.danmaku.bili}
    baseIntent={act=android.intent.action.MAIN cmp=tv.danmaku.bili/.MainActivityV2}
  * Recent #3: Task{1112 #13 type=standard A=10150:com.dead.app}
    realActivity=com.dead.app/.MainActivity
---LRU---
  Proc # 0: fg     T/A/TOP  trm: 0 28412:com.tencent.mm/u0a123 (top-activity)
  Proc # 1: cch    B/ /CEM  trm: 0 19304:tv.danmaku.bili:push/u0a140 (cch-empty)
  Proc # 2: prcp   F/S/FGS  trm: 0 11220:com.android.systemui/1000 (fg-service)
  Proc # 3: cch    B/ /CEM  trm: 0 22222:com.bbk.launcher2/u0a10 (cch-empty)
`
	got := ParseBackgroundAppsOutput(raw)
	if len(got) != 2 {
		t.Fatalf("expected 2 live background recent apps, got %+v", got)
	}
	if got[0].Package != "com.tencent.mm" || !got[0].ActiveProc || !got[0].FromRecent {
		t.Fatalf("expected WeChat first with ActiveProc+FromRecent, got %+v", got[0])
	}
	if got[1].Package != "tv.danmaku.bili" || !got[1].ActiveProc || !got[1].FromRecent {
		t.Fatalf("expected Bilibili second (subprocess normalized), got %+v", got[1])
	}

	// 2. When recents are empty (ROM restriction), falls back to non-ignored live LRU packages.
	lruOnly := `
---RECENTS---
---LRU---
  Proc # 0: fg 1001:com.android.systemui/1000
  Proc # 1: cch 1002:org.telegram.messenger/u0a201
  Proc # 2: cch 1003:org.telegram.messenger:push/u0a201
`
	gotLRU := ParseBackgroundAppsOutput(lruOnly)
	if len(gotLRU) != 1 || gotLRU[0].Package != "org.telegram.messenger" || !gotLRU[0].ActiveProc || gotLRU[0].FromRecent {
		t.Fatalf("expected deduplicated LRU fallback for Telegram, got %+v", gotLRU)
	}
}

func TestVolumeIndexForPct(t *testing.T) {
	if got := VolumeIndexForPct(80, 0, 150); got != 120 {
		t.Fatalf("expected 80%% of 0..150 = 120, got %d", got)
	}
	if got := VolumeIndexForPct(40, 0, 15); got != 6 {
		t.Fatalf("expected 40%% of 0..15 = 6, got %d", got)
	}
	if got := VolumeIndexForPct(-10, 0, 150); got != 0 {
		t.Fatalf("expected clamped 0, got %d", got)
	}
	if got := VolumeIndexForPct(120, 0, 150); got != 150 {
		t.Fatalf("expected clamped 150, got %d", got)
	}
	if got := VolumeIndexForPct(100, 0, 0); got != 15 {
		t.Fatalf("expected invalid max fallback 15, got %d", got)
	}
}

func TestVolumeNativeStepsAndLevelConversion(t *testing.T) {
	// 1. Standard 0..15 device: 15 native steps, unit=1, tol=0
	if u, n := VolumeStepUnit(0, 15), VolumeNativeSteps(0, 15); u != 1 || n != 15 {
		t.Fatalf("0..15 unit=%d steps=%d, want 1, 15", u, n)
	}
	if tol := (VolumeStepUnit(0, 15) - 1) / 2; tol != 0 {
		t.Fatalf("0..15 tolerance = %d, want 0", tol)
	}
	if lvl := VolumeLevelForIndex(7, 0, 15); lvl != 7 {
		t.Fatalf("VolumeLevelForIndex(7, 0, 15) = %d, want 7", lvl)
	}
	if idx := VolumeIndexForLevel(8, 0, 15); idx != 8 {
		t.Fatalf("VolumeIndexForLevel(8, 0, 15) = %d, want 8", idx)
	}

	// 2. OriginOS 0..150 device: 15 native steps, unit=10, tol=4, exact 7->70, 8->80
	if u, n := VolumeStepUnit(0, 150), VolumeNativeSteps(0, 150); u != 10 || n != 15 {
		t.Fatalf("0..150 unit=%d steps=%d, want 10, 15", u, n)
	}
	if tol := (VolumeStepUnit(0, 150) - 1) / 2; tol != 4 {
		t.Fatalf("0..150 tolerance = %d, want 4", tol)
	}
	if lvl := VolumeLevelForIndex(70, 0, 150); lvl != 7 {
		t.Fatalf("VolumeLevelForIndex(70, 0, 150) = %d, want 7", lvl)
	}
	if idx := VolumeIndexForLevel(7, 0, 150); idx != 70 {
		t.Fatalf("VolumeIndexForLevel(7, 0, 150) = %d, want 70", idx)
	}
	if idx := VolumeIndexForLevel(8, 0, 150); idx != 80 {
		t.Fatalf("VolumeIndexForLevel(8, 0, 150) = %d, want 80", idx)
	}
	if pct := VolumePctForLevel(7, 0, 150); pct != 47 {
		t.Fatalf("VolumePctForLevel(7, 0, 150) = %d, want 47", pct)
	}

	// 3. 25-step and 30-step devices (e.g. Pixel / Samsung fine volume)
	if u, n := VolumeStepUnit(0, 25), VolumeNativeSteps(0, 25); u != 1 || n != 25 {
		t.Fatalf("0..25 unit=%d steps=%d, want 1, 25", u, n)
	}
	if idx := VolumeIndexForLevel(13, 0, 25); idx != 13 {
		t.Fatalf("VolumeIndexForLevel(13, 0, 25) = %d, want 13", idx)
	}
	if u, n := VolumeStepUnit(0, 30), VolumeNativeSteps(0, 30); u != 1 || n != 30 {
		t.Fatalf("0..30 unit=%d steps=%d, want 1, 30", u, n)
	}

	// 4. Invalid range fallback -> 15 steps
	if n := VolumeNativeSteps(0, 0); n != 15 {
		t.Fatalf("0..0 fallback steps = %d, want 15", n)
	}
	if idx := VolumeIndexForLevel(10, 0, 0); idx != 10 {
		t.Fatalf("0..0 fallback VolumeIndexForLevel(10) = %d, want 10", idx)
	}
	if lvl := VolumeLevelForIndex(12, 0, 0); lvl != 12 {
		t.Fatalf("0..0 fallback VolumeLevelForIndex(12) = %d, want 12", lvl)
	}
}

func TestParseNotificationsDump(t *testing.T) {
	raw := `
NOTIFICATION MANAGER (dumpsys notification)
  Notification List:
    NotificationRecord(0x01: pkg=com.mobile.iroaming user=UserHandle{0} id=0 tag=g:sum importance=2 key=0|com.mobile.iroaming|0|g:sum|10275 : Notification(channel=2 flags=ONGOING_EVENT|GROUP_SUMMARY|AUTOGROUP_SUMMARY))
      flags=ONGOING_EVENT|GROUP_SUMMARY|AUTOGROUP_SUMMARY
      when=1797238458173/1797238458173
      android.title=String (Summary Header)
    NotificationRecord(0x02: pkg=com.iqoo.secure user=UserHandle{0} id=16787224 tag=null importance=2 key=0|com.iqoo.secure|16787224|null|10255: Notification(channel=Silent flags=ONGOING_EVENT|NO_DISMISS))
      flags=ONGOING_EVENT|NO_DISMISS
      when=1797249000000/1797249000000
      android.title=String (手机管家)
      android.text=String (正在保护设备安全)
      effectiveNotificationChannel=NotificationChannel{mId='Silent', mName=后台防护, mDescription=}
    NotificationRecord(0x03: pkg=com.tencent.mm user=UserHandle{0} id=4097 tag=null importance=4 key=0|com.tencent.mm|4097|null|10123: Notification(channel=msg flags=AUTO_CANCEL))
      flags=AUTO_CANCEL
      when=1797245000000/1797245000000
      android.title=SpannableString (张三)
      android.text=String (第一行消息 :)
第二行补充)
      android.bigText=SpannableStringBuilder (第一行消息 :)
第二行补充完整内容)
      effectiveNotificationChannel=NotificationChannel{mId='msg', mName=聊天消息, mDescription=}
    NotificationRecord(0x03b: pkg=com.tencent.mm user=UserHandle{0} id=4097 tag=null importance=4 key=0|com.tencent.mm|4097|null|10123: Notification(channel=msg flags=AUTO_CANCEL))
      flags=AUTO_CANCEL
      when=1797245000000/1797245000000
      android.title=String (张三)
      android.text=String (duplicate)
    NotificationRecord(0x04: pkg=android user=UserHandle{-1} id=62 tag=null importance=2 key=-1|android|62|null|1000: Notification(channel=DEV flags=AUTO_CANCEL))
      flags=AUTO_CANCEL
      when=1797248000000/1797248000000
      android.title=String (已开启无线调试)
      android.text=String (点击关闭无线调试)
  NextSection:
    ShouldStopHere=true
`
	list := ParseNotificationsDump(raw)
	if len(list) != 3 {
		t.Fatalf("expected 3 deduplicated non-summary notifications, got %d: %+v", len(list), list)
	}
	// Regular notifications sorted newest-first before ongoing.
	if list[0].Package != "android" || !list[0].IsSystem || list[0].IsOngoing {
		t.Fatalf("expected newest regular system notification first, got %+v", list[0])
	}
	if list[1].Package != "com.tencent.mm" || list[1].IsSystem || list[1].IsOngoing {
		t.Fatalf("expected WeChat notification second, got %+v", list[1])
	}
	if list[1].Title != "张三" || list[1].Text != "第一行消息 :) 第二行补充完整内容" || list[1].FullText != "第一行消息 :)\n第二行补充完整内容" || list[1].ChannelName != "聊天消息" {
		t.Fatalf("unexpected WeChat notification parsed fields: %+v", list[1])
	}
	if list[2].Package != "com.iqoo.secure" || !list[2].IsOngoing || list[2].ChannelName != "后台防护" {
		t.Fatalf("expected ongoing notification last, got %+v", list[2])
	}
}

func TestIsNotificationEventLine(t *testing.T) {
	positives := []string{
		"12-15 00:27:56.877  1995  1995 I notification_enqueue: [0,10123,com.tencent.mm,4097,NULL,0,Notification(...)]",
		"12-15 00:27:56.877  1995  1995 I notification_cancel: [0,10123,com.tencent.mm,4097,NULL,0,0,8,0,NULL]",
		"12-15 00:27:56.877  1995  1995 I notification_canceled: [0,10123,com.tencent.mm,4097,NULL,0,8,NULL]",
		"12-15 00:32:47.757  1995  1995 I notification_cancel_all: [0,10123,com.tencent.mm,0,0,0,9,NULL]",
	}
	for _, line := range positives {
		if !IsNotificationEventLine(line) {
			t.Fatalf("expected notification event line match for %q", line)
		}
	}
	negatives := []string{
		"12-15 00:27:56.877  1995  1995 I notification_alert: [0,10123,com.tencent.mm]",
		"12-15 00:27:56.877  1995  1995 I notification_panel_revealed: [1]",
		"12-15 00:27:56.877  1995  1995 I am_proc_start: [0,1234,10123,com.tencent.mm]",
	}
	for _, line := range negatives {
		if IsNotificationEventLine(line) {
			t.Fatalf("did not expect notification event match for %q", line)
		}
	}
}

func TestIsDevicePowerLockEventLine(t *testing.T) {
	positives := []string{
		"12-15 21:12:06.923  1995  3454 I wm_set_keyguard_shown: [0,1,0,1,0,keyguardGoingAway]",
		"12-15 21:12:07.236  1995  3070 I wm_set_keyguard_occluded: [0,0,0,setOccluded]",
		"12-15 21:11:25.932  1995  2790 I screen_toggled: 1",
		"12-15 21:11:25.954  1995  2790 I power_screen_state: [1,0,0,0,23]",
	}
	for _, line := range positives {
		if !IsDevicePowerLockEventLine(line) {
			t.Fatalf("expected power/lock event line match for %q", line)
		}
	}
	negatives := []string{
		"12-15 00:27:56.877  1995  1995 I notification_enqueue: [0,10123,com.tencent.mm,4097,NULL,0,Notification(...)]",
		"12-15 00:27:56.877  1995  1995 I am_proc_start: [0,1234,10123,com.tencent.mm]",
	}
	for _, line := range negatives {
		if IsDevicePowerLockEventLine(line) {
			t.Fatalf("did not expect power/lock event match for %q", line)
		}
	}
}

func TestIsValidPNG(t *testing.T) {
	valid := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}
	if !IsValidPNG(valid) {
		t.Fatal("expected valid PNG magic header accepted")
	}
	if IsValidPNG(nil) || IsValidPNG([]byte("not a png")) || IsValidPNG([]byte{0x89, 'P', 'N', 'G'}) {
		t.Fatal("expected invalid PNG payloads rejected")
	}
}

func TestParseMediaSessionVolumeOutput(t *testing.T) {
	raw := "[V] will control stream=3 (STREAM_MUSIC)\n[V] volume is 120 in range [0..150]\n"
	cur, minV, maxV, ok := ParseMediaSessionVolumeOutput(raw)
	if !ok || cur != 120 || minV != 0 || maxV != 150 {
		t.Fatalf("unexpected parse result: ok=%v cur=%d range=[%d..%d]", ok, cur, minV, maxV)
	}
	if pct := VolumePctForIndex(120, 0, 150); pct != 80 {
		t.Fatalf("expected 120/150 -> 80%%, got %d", pct)
	}
	if pct := VolumePctForIndex(0, 0, 0); pct != 0 {
		t.Fatalf("expected invalid range 0%%, got %d", pct)
	}
}

func TestComputeVolumeKeySteps(t *testing.T) {
	// OriginOS 0..150 range (~10 units per key step): 120 -> 59 rounds cleanly to 6 down presses
	p1 := ComputeVolumeKeySteps(120, 59, 0, 150)
	if p1.KeyCode != "25" || p1.Count != 6 {
		t.Fatalf("expected 6 KEYCODE_VOLUME_DOWN presses for 120->59, got %+v", p1)
	}
	// Mute ceiling guarantees reaching 0 even if non-multiple of step (e.g. 125 -> 0 needs ceil=13)
	pMute := ComputeVolumeKeySteps(125, 0, 0, 150)
	if pMute.KeyCode != "25" || pMute.Count != 13 {
		t.Fatalf("expected 13 KEYCODE_VOLUME_DOWN presses to guarantee 0%% mute from 125, got %+v", pMute)
	}
	// Raise on standard 0..15 range (step=1): 6 -> 12
	pUp := ComputeVolumeKeySteps(6, 12, 0, 15)
	if pUp.KeyCode != "24" || pUp.Count != 6 {
		t.Fatalf("expected 6 KEYCODE_VOLUME_UP presses for 6->12 on 0..15, got %+v", pUp)
	}
	// Max ceiling guarantees reaching 150 from 94 -> ceil((150-94)/10)=6
	pMax := ComputeVolumeKeySteps(94, 150, 0, 150)
	if pMax.KeyCode != "24" || pMax.Count != 6 {
		t.Fatalf("expected 6 KEYCODE_VOLUME_UP presses for 94->150, got %+v", pMax)
	}
	// Equal current and target produces no presses
	pEq := ComputeVolumeKeySteps(120, 120, 0, 150)
	if pEq.Count != 0 {
		t.Fatalf("expected 0 presses for identical target, got %+v", pEq)
	}
}

func TestParseNotificationTextLinesAndShellSingleQuote(t *testing.T) {
	raw := `
NOTIFICATION MANAGER (dumpsys notification)
  Notification List:
    NotificationRecord(0x09: pkg=com.tencent.mm user=UserHandle{0} id=10 tag=null importance=4 key=0|com.tencent.mm|10|tag's|10123: Notification(channel=msg flags=AUTO_CANCEL))
      flags=AUTO_CANCEL
      when=1797250000000
      android.title=String (工作群)
      android.text=String (3条新消息)
      android.textLines=CharSequence[] ([Alice: 第一条详细内容, Bob: 第二条换行消息])
`
	list := ParseNotificationsDump(raw)
	if len(list) != 1 {
		t.Fatalf("expected 1 parsed inbox notification, got %+v", list)
	}
	if list[0].FullText != "Alice: 第一条详细内容\nBob: 第二条换行消息" {
		t.Fatalf("expected textLines preserved in FullText, got %q", list[0].FullText)
	}
	quoted := shellSingleQuote("0|com.tencent.mm|10|tag's|10123")
	wantQuoted := `'0|com.tencent.mm|10|tag'\''s|10123'`
	if quoted != wantQuoted {
		t.Fatalf("shellSingleQuote = %q, want %q", quoted, wantQuoted)
	}
}

func TestParseNotificationActionsAndEquality(t *testing.T) {
	raw := `
NOTIFICATION MANAGER (dumpsys notification)
  Notification List:
    NotificationRecord(0x01: pkg=com.tencent.mm user=UserHandle{0} id=101 tag=null importance=4 key=0|com.tencent.mm|101|null|10123: Notification(channel=msg flags=AUTO_CANCEL actions=3))
      flags=AUTO_CANCEL
      when=1797251000000
      android.title=String (张三)
      android.text=String (在吗？)
      actions={
          [0] "标为已读" -> PendingIntent{6929b5f: PendingIntentRecord{ad6eda2 com.tencent.mm broadcastIntent}}
          [1] "A=B \"回复\"" -> PendingIntent{23d49ac: PendingIntentRecord{736ba33 com.tencent.mm startActivity}}
          [2] "Ignored" -> null
      }
    NotificationRecord(0x02: pkg=com.fclash.app user=UserHandle{0} id=1 tag=null importance=2 key=0|com.fclash.app|1|null|10806: Notification(channel=FlClash flags=ONGOING_EVENT|FOREGROUND_SERVICE actions=1))
      flags=ONGOING_EVENT|FOREGROUND_SERVICE
      when=1797250000000
      android.title=String (FlClash)
      android.text=String (Running)
      actions={
          [0] "Stop" -> PendingIntent{3013364: PendingIntentRecord{4983153 com.fclash.app startActivity}}
      }
    NotificationRecord(0x03: pkg=org.telegram.messenger user=UserHandle{0} id=2 tag=null importance=3 key=0|org.telegram.messenger|2|null|10124: Notification(channel=msg flags=AUTO_CANCEL))
      flags=AUTO_CANCEL
      when=1797249000000
      android.title=String (Channel)
      android.text=String (No actions here)
`

	list := ParseNotificationsDump(raw)
	if len(list) != 3 {
		t.Fatalf("expected 3 notifications, got %d: %+v", len(list), list)
	}

	wx := list[0]
	if len(wx.Actions) != 3 {
		t.Fatalf("expected 3 parsed actions on WeChat, got %+v", wx.Actions)
	}
	if wx.Actions[0] != (NotificationAction{Index: 0, Title: "标为已读", HasPendingIntent: true, IsActivity: false}) {
		t.Fatalf("unexpected action[0]: %+v", wx.Actions[0])
	}
	if wx.Actions[1].Index != 1 || wx.Actions[1].Title != `A=B \"回复\"` || !wx.Actions[1].HasPendingIntent || !wx.Actions[1].IsActivity {
		t.Fatalf("unexpected action[1]: %+v", wx.Actions[1])
	}
	if wx.Actions[2].HasPendingIntent {
		t.Fatalf("expected null PendingIntent for action[2], got %+v", wx.Actions[2])
	}

	if len(list[1].Actions) != 0 {
		t.Fatalf("expected 0 actions on no-action notification, got %+v", list[1].Actions)
	}
	if !list[2].IsOngoing || len(list[2].Actions) != 1 || list[2].Actions[0].Title != "Stop" || !list[2].Actions[0].IsActivity {
		t.Fatalf("expected ongoing Stop action on FlClash, got %+v", list[2])
	}

	copyList := append([]DeviceNotification(nil), list...)
	copyList[0].Actions = append([]NotificationAction(nil), list[0].Actions...)
	if !DeviceNotificationsEqual(list, copyList) {
		t.Fatal("expected equal notification slices to compare true")
	}
	copyList[0].Actions[0].Title = "已改"
	if DeviceNotificationsEqual(list, copyList) {
		t.Fatal("expected action title change to compare false")
	}
}

func TestParseDeviceLockStateOutput(t *testing.T) {
	vivoLocked := `---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=1, isActiveUnlockRunning=0, strongAuthRequired=0x0
: deviceLocked=0
 User "应用分身" (id=999, flags=0x20001010) (profile with unified challenge): deviceLocked=1
---WIN---
    mKeyguardOccluded=false mKeyguardOccludedChanged=false mPendingKeyguardOccluded=false
        mInputRestricted=true
`
	if locked, known := ParseDeviceLockStateOutput(vivoLocked); !known || !locked {
		t.Fatalf("vivoLocked = (%v, %v), want (true, true)", locked, known)
	}

	vivoUnlocked := `---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=0, isActiveUnlockRunning=0
: deviceLocked=0
 User "应用分身" (id=999, flags=0x20001010): deviceLocked=1
---WIN---
    mKeyguardOccluded=false mKeyguardOccludedChanged=false
        mInputRestricted=false
`
	if locked, known := ParseDeviceLockStateOutput(vivoUnlocked); !known || locked {
		t.Fatalf("vivoUnlocked = (%v, %v), want (false, true)", locked, known)
	}

	// id=0 fallback when "(current)" label is absent, ignoring wrapped XSpace line.
	id0Only := `---TRUST---
: deviceLocked=0
 User "Owner" (id=0, flags=0x4c13): deviceLocked=1
`
	if locked, known := ParseDeviceLockStateOutput(id0Only); !known || !locked {
		t.Fatalf("id0Only = (%v, %v), want (true, true)", locked, known)
	}

	// Fallback to ---WIN--- mShowingLockscreen / mKeyguardOccluded
	winShowing := `---TRUST---
---WIN---
  mShowingLockscreen=true mKeyguardOccluded=false
  mInputRestricted=true
`
	if locked, known := ParseDeviceLockStateOutput(winShowing); !known || !locked {
		t.Fatalf("winShowing = (%v, %v), want (true, true)", locked, known)
	}

	winOccluded := `---TRUST---
---WIN---
  mShowingLockscreen=true mKeyguardOccluded=true
`
	if locked, known := ParseDeviceLockStateOutput(winOccluded); !known || locked {
		t.Fatalf("winOccluded = (%v, %v), want (false, true)", locked, known)
	}

	winInputRestricted := `---TRUST---
---WIN---
    mKeyguardOccluded=false
    mInputRestricted=true
`
	if locked, known := ParseDeviceLockStateOutput(winInputRestricted); !known || !locked {
		t.Fatalf("winInputRestricted = (%v, %v), want (true, true)", locked, known)
	}

	if locked, known := ParseDeviceLockStateOutput(""); known || locked {
		t.Fatalf("empty output = (%v, %v), want (false, false)", locked, known)
	}
	if locked, known := ParseDeviceLockStateOutput("---TRUST---\n---WIN---\n"); known || locked {
		t.Fatalf("no flags output = (%v, %v), want (false, false)", locked, known)
	}

	// Swipe (non-secure) lockscreen: trust says deviceLocked=0, window policy shows lockscreen
	swipeLockscreen := `---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): deviceLocked=0
---WIN---
  mShowingLockscreen=true mKeyguardOccluded=false
---PWR---
  mWakefulness=Awake
`
	if locked, known := ParseDeviceLockStateOutput(swipeLockscreen); !known || !locked {
		t.Fatalf("swipeLockscreen = (%v, %v), want (true, true)", locked, known)
	}

	// Wakefulness Asleep/Dozing forces locked=true even without trust/win
	for _, w := range []string{"Asleep", "Dozing"} {
		asleepOut := "---TRUST---\n---WIN---\n---PWR---\n  mWakefulness=" + w + "\n"
		if locked, known := ParseDeviceLockStateOutput(asleepOut); !known || !locked {
			t.Fatalf("mWakefulness=%s = (%v, %v), want (true, true)", w, locked, known)
		}
	}

	// mWakefulness=Awake alone without trust/win remains unknown (lockscreen could be lit)
	awakeOnly := "---TRUST---\n---WIN---\n---PWR---\n  mWakefulness=Awake\n"
	if locked, known := ParseDeviceLockStateOutput(awakeOnly); known || locked {
		t.Fatalf("awakeOnly = (%v, %v), want (false, false)", locked, known)
	}
}

func TestParseDeviceQuickStatePhysicalDisplayPower(t *testing.T) {
	sfOffWithVirtualOn := `BT=1
---DISP---
Display 4627039422300187648
    powerMode=Off
Virtual Display 11529215050090342057
    powerMode=On
  mWakefulness=Awake
`
	st := ParseDeviceQuickStateOutput(sfOffWithVirtualOn)
	if !st.PhysicalScreenKnown || !st.PhysicalScreenOff {
		t.Fatalf("expected physical screen off despite virtual display on, got known=%v off=%v", st.PhysicalScreenKnown, st.PhysicalScreenOff)
	}
	if st.DeviceLockedKnown || st.DeviceLocked {
		t.Fatalf("expected Awake alone without TRUST/WIN to leave DeviceLockedKnown=false, got known=%v locked=%v", st.DeviceLockedKnown, st.DeviceLocked)
	}

	sfOn := `---DISP---
Display 4627039422300187648
    powerMode=On
  mWakefulness=Awake
`
	stOn := ParseDeviceQuickStateOutput(sfOn)
	if !stOn.PhysicalScreenKnown || stOn.PhysicalScreenOff {
		t.Fatalf("expected physical screen on, got known=%v off=%v", stOn.PhysicalScreenKnown, stOn.PhysicalScreenOff)
	}

	sfUnlocked := `---DISP---
Display 4627039422300187648
    powerMode=On
  mWakefulness=Awake
---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): deviceLocked=0
---WIN---
  mKeyguardOccluded=false mInputRestricted=false
`
	stUnlocked := ParseDeviceQuickStateOutput(sfUnlocked)
	if !stUnlocked.PhysicalScreenKnown || stUnlocked.PhysicalScreenOff || !stUnlocked.DeviceLockedKnown || stUnlocked.DeviceLocked {
		t.Fatalf("expected unlocked screen on, got %+v", stUnlocked)
	}

	litLockscreen := `---DISP---
Display 4627039422300187648
    powerMode=On
  mWakefulness=Awake
---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): deviceLocked=1
---WIN---
  mInputRestricted=true
`
	stLitLock := ParseDeviceQuickStateOutput(litLockscreen)
	if !stLitLock.DeviceLockedKnown || !stLitLock.DeviceLocked {
		t.Fatalf("expected locked while Awake, got known=%v locked=%v", stLitLock.DeviceLockedKnown, stLitLock.DeviceLocked)
	}

	unlockedScreenOff := `---DISP---
Display 4627039422300187648
    powerMode=Off
  mWakefulness=Awake
---TRUST---
 User "Owner" (id=0, flags=0x4c13) (current): deviceLocked=0
---WIN---
  mInputRestricted=false
`
	stUnlockedOff := ParseDeviceQuickStateOutput(unlockedScreenOff)
	if !stUnlockedOff.PhysicalScreenKnown || !stUnlockedOff.PhysicalScreenOff || !stUnlockedOff.DeviceLockedKnown || stUnlockedOff.DeviceLocked {
		t.Fatalf("expected physical screen off & unlocked, got %+v", stUnlockedOff)
	}

	// Ignore virtual-only powerMode and fall back to mWakefulness when physical Display line is absent.
	fallbackAsleep := `---DISP---
Virtual Display 11529215050090342057
    powerMode=On
  mWakefulness=Asleep
`
	stFallback := ParseDeviceQuickStateOutput(fallbackAsleep)
	if !stFallback.PhysicalScreenKnown || !stFallback.PhysicalScreenOff {
		t.Fatalf("expected mWakefulness=Asleep fallback off, got known=%v off=%v", stFallback.PhysicalScreenKnown, stFallback.PhysicalScreenOff)
	}
	if !stFallback.DeviceLockedKnown || !stFallback.DeviceLocked {
		t.Fatalf("expected mWakefulness=Asleep to set DeviceLockedKnown=true DeviceLocked=true, got %+v", stFallback)
	}

	empty := ParseDeviceQuickStateOutput("---DISP---\n")
	if empty.PhysicalScreenKnown || empty.PhysicalScreenOff || empty.DeviceLockedKnown || empty.DeviceLocked {
		t.Fatalf("expected unknown display power and lock when ---DISP--- empty, got %+v", empty)
	}
}

func TestParseDevicePowerLockStateOutput(t *testing.T) {
	unlockedOff := ParseDevicePowerLockStateOutput(`---DISP---
Display 4627039422300187648
    powerMode=Off
  mWakefulness=Awake
---TRUST---
 User "Owner" (id=0) (current): deviceLocked=0
---WIN---
  mInputRestricted=false
`)
	if !unlockedOff.PhysicalScreenKnown || !unlockedOff.PhysicalScreenOff || !unlockedOff.DeviceLockedKnown || unlockedOff.DeviceLocked {
		t.Fatalf("unexpected unlockedOff: %+v", unlockedOff)
	}

	lockedAsleep := ParseDevicePowerLockStateOutput(`---DISP---
Display 4627039422300187648
    powerMode=Off
  mWakefulness=Asleep
---TRUST---
 User "Owner" (id=0) (current): deviceLocked=1
---WIN---
  mInputRestricted=true
`)
	if !lockedAsleep.PhysicalScreenKnown || !lockedAsleep.PhysicalScreenOff || !lockedAsleep.DeviceLockedKnown || !lockedAsleep.DeviceLocked {
		t.Fatalf("unexpected lockedAsleep: %+v", lockedAsleep)
	}

	awakeOnly := ParseDevicePowerLockStateOutput("---DISP---\n  mWakefulness=Awake\n---TRUST---\n---WIN---\n")
	if !awakeOnly.PhysicalScreenKnown || awakeOnly.PhysicalScreenOff || awakeOnly.DeviceLockedKnown || awakeOnly.DeviceLocked {
		t.Fatalf("expected awakeOnly to leave DeviceLockedKnown=false, got %+v", awakeOnly)
	}
}

func TestParseCmdDisplayPowerOutput(t *testing.T) {
	cases := []struct {
		name       string
		out        string
		wantOK     bool
		wantLocked bool
	}{
		{"off", "OK:CMD_DISPLAY:off\n", true, false},
		{"on", "OK:CMD_DISPLAY:on\n", true, false},
		{"woke", "OK:CMD_DISPLAY:on:woke\r\n", true, false},
		{"locked", "ERR:DEVICE_LOCKED\n", false, true},
		{"unsupported", "UNSUPPORTED:CMD_DISPLAY\n", false, false},
		{"err_off", "ERR:CMD_DISPLAY:off\n", false, false},
		{"empty", "", false, false},
	}
	for _, tc := range cases {
		if got := ParseCmdDisplayPowerOutput(tc.out); got != tc.wantOK {
			t.Fatalf("%s: ParseCmdDisplayPowerOutput(%q) = %v, want %v", tc.name, tc.out, got, tc.wantOK)
		}
		gotOK, gotLocked := parseCmdDisplayPowerResult(tc.out)
		if gotOK != tc.wantOK || gotLocked != tc.wantLocked {
			t.Fatalf("%s: parseCmdDisplayPowerResult(%q) = (%v, %v), want (%v, %v)", tc.name, tc.out, gotOK, gotLocked, tc.wantOK, tc.wantLocked)
		}
	}
}

func TestParseRemoteSubmixStreamState(t *testing.T) {
	activeDump := `
- STREAM_VOICE_CALL:
   Devices: earpiece(1)
- STREAM_MUSIC:
   Muted: false
   Min: 0
   Max: 150
   streamVolume:80
   Current: 2 (speaker): 20, 80 (bt_a2dp): 90, 8000 (remote_submix): 80, 40000 (hdmi_arc): 150
   Devices: remote_submix(8000)
- STREAM_ALARM:
   Muted: false
   Max: 15
`
	st := ParseRemoteSubmixStreamState(activeDump)
	if !st.Active || st.Muted || st.Min != 0 || st.Max != 150 || !st.HasMax || st.Cur != 80 || !st.HasCur {
		t.Fatalf("unexpected active remote_submix parse: %+v", st)
	}

	speakerDump := `
- STREAM_MUSIC:
   Muted: false
   Min: 0
   Max: 150
   streamVolume:20
   Current: 2 (speaker): 20, 8000 (remote_submix): 80
   Devices: speaker(2)
- STREAM_ALARM:
   Devices: remote_submix(8000)
`
	stSpeaker := ParseRemoteSubmixStreamState(speakerDump)
	if stSpeaker.Active {
		t.Fatalf("expected Active=false when STREAM_MUSIC uses speaker and only STREAM_ALARM lists remote_submix, got %+v", stSpeaker)
	}

	fallbackDump := `
- STREAM_MUSIC:
   Muted: true
   Min: 0
   Max: 150
   Current: 2 (speaker): 10, 8000 (remote_submix): 120, 40000 (hdmi_arc): 150
   Devices: remote_submix(8000)
`
	stFallback := ParseRemoteSubmixStreamState(fallbackDump)
	if !stFallback.Active || !stFallback.Muted || stFallback.Cur != 120 || !stFallback.HasCur || stFallback.Max != 150 {
		t.Fatalf("unexpected fallback remote_submix parse: %+v", stFallback)
	}
}
