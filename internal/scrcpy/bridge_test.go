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
`
	legacy := ParseDeviceQuickStateOutput(legacyRaw)
	if legacy.HasFloatBright || !legacy.AutoBrightness || !legacy.PowerSaverEnabled || legacy.BrightnessPct != 50 {
		t.Fatalf("expected legacy 50%% auto brightness & power saver, got %+v", legacy)
	}
	if !legacy.BatteryKnown || legacy.BatteryLevel != 20 || legacy.BatteryCharging {
		t.Fatalf("expected 20%% discharging battery, got %+v", legacy)
	}

	oemRaw := `
BI=2048
---BAT---
  level: invalid
`
	oem := ParseDeviceQuickStateOutput(oemRaw)
	if oem.BrightnessPct != 50 || oem.BatteryKnown || oem.BatteryLevel != -1 {
		t.Fatalf("expected 4095-scale 50%% brightness and unknown battery, got %+v", oem)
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
	if list[1].Title != "张三" || list[1].Text != "第一行消息 :) 第二行补充完整内容" || list[1].ChannelName != "聊天消息" {
		t.Fatalf("unexpected WeChat notification parsed fields: %+v", list[1])
	}
	if list[2].Package != "com.iqoo.secure" || !list[2].IsOngoing || list[2].ChannelName != "后台防护" {
		t.Fatalf("expected ongoing notification last, got %+v", list[2])
	}
}
