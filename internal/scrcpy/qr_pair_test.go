package scrcpy

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewQRPairingSessionAndPayload(t *testing.T) {
	s1, err := NewQRPairingSession()
	if err != nil {
		t.Fatalf("NewQRPairingSession failed: %v", err)
	}
	s2, err := NewQRPairingSession()
	if err != nil {
		t.Fatalf("second NewQRPairingSession failed: %v", err)
	}
	if !strings.HasPrefix(s1.ServiceName, qrServicePrefix) {
		t.Fatalf("expected service prefix %q, got %q", qrServicePrefix, s1.ServiceName)
	}
	if len(s1.Password) != qrPasswordLen {
		t.Fatalf("expected password length %d, got %d (%q)", qrPasswordLen, len(s1.Password), s1.Password)
	}
	wantPayload := "WIFI:T:ADB;S:" + s1.ServiceName + ";P:" + s1.Password + ";;"
	if s1.Payload != wantPayload {
		t.Fatalf("Payload = %q, want %q", s1.Payload, wantPayload)
	}
	if s1.ServiceName == s2.ServiceName || s1.Password == s2.Password {
		t.Fatalf("expected unique random credentials across sessions: %+v vs %+v", s1, s2)
	}
	if s1.Size != 29 || len(s1.Modules) != s1.Size*s1.Size {
		t.Fatalf("expected Version 3 (29x29) QR matrix, got size=%d modules=%d", s1.Size, len(s1.Modules))
	}
	// Top-left finder pattern corner (0,0) is always dark in standard QR codes.
	if !s1.Black(0, 0) {
		t.Fatal("expected finder pattern corner (0,0) to be dark")
	}
	if s1.Black(-1, 0) || s1.Black(0, -1) || s1.Black(s1.Size, 0) || s1.Black(0, s1.Size) {
		t.Fatal("expected out-of-bounds Black() queries to return false")
	}

	if _, err := NewQRPairingSessionWithCreds("", "pass1234"); err == nil {
		t.Fatal("expected error for empty service name")
	}
	if _, err := NewQRPairingSessionWithCreds("studio-bad;name", "pass1234"); err == nil {
		t.Fatal("expected error for semicolon in service name")
	}
	if _, err := NewQRPairingSessionWithCreds("studio-ok1234", "bad:pass"); err == nil {
		t.Fatal("expected error for colon in password")
	}
}

func TestParseMDNSPairingServicesAndLookup(t *testing.T) {
	raw := "List of discovered mdns services\n" +
		"studio-abc1234567\t_adb-tls-pairing._tcp\t[fe80::1]:39998\n" +
		"studio-abc1234567\t_adb-tls-pairing._tcp.local.\t192.168.1.50:39999\n" +
		"studio-abc1234567\t_adb-tls-pairing._tcp.\t192.168.1.50:39999\n" +
		"adb-DEMO0001-conn\t_adb-tls-connect._tcp\t192.168.1.50:34023\n" +
		"studio-other99999\t_adb-tls-pairing._tcp.\t192.168.1.88:40111\n"

	pairing := ParseMDNSPairingServicesOutput(raw)
	if len(pairing) != 3 {
		t.Fatalf("expected 3 deduplicated pairing services (IPv6 + IPv4 + other), got %+v", pairing)
	}
	// IPv4 endpoint must be preferred over IPv6 link-local for the same service name.
	svc, ok := FindQRPairingService(pairing, "STUDIO-ABC1234567")
	if !ok || svc.Address != "192.168.1.50:39999" {
		t.Fatalf("FindQRPairingService failed to prefer IPv4: ok=%v svc=%+v", ok, svc)
	}
	if _, ok := FindQRPairingService(pairing, "studio-missing"); ok {
		t.Fatal("expected missing service name not found")
	}

	connect := ParseMDNSServicesOutput(raw)
	connect = append(connect, MDNSService{Name: "other", Type: "_adb-tls-connect._tcp", Address: "192.168.1.88:41234"})
	ordered := PrioritizeMDNSServicesForHost(connect, "192.168.1.88")
	if len(ordered) != 2 || ordered[0].Address != "192.168.1.88:41234" {
		t.Fatalf("expected matching host prioritized first, got %+v", ordered)
	}
}

func TestWatchQRPairingConnectedFlow(t *testing.T) {
	sess, err := NewQRPairingSessionWithCreds("studio-test123456", "PassWord1234")
	if err != nil {
		t.Fatal(err)
	}

	var pollCount atomic.Int32
	var pairedAddr, pairedPass string
	var updates []QRPairingUpdate

	ops := qrPairingOps{
		pollInterval: 5 * time.Millisecond,
		queryMDNS: func(ctx context.Context) ([]MDNSService, []MDNSService, error) {
			n := pollCount.Add(1)
			connect := []MDNSService{{Name: "adb-PHONE-1", Type: "_adb-tls-connect._tcp", Address: "192.168.1.50:34023"}}
			if n == 1 {
				return connect, nil, nil
			}
			pairing := []MDNSService{{Name: sess.ServiceName, Type: "_adb-tls-pairing._tcp", Address: "192.168.1.50:39123"}}
			return connect, pairing, nil
		},
		pair: func(ctx context.Context, addr, password string) (string, string, error) {
			pairedAddr = addr
			pairedPass = password
			return "192.168.1.50:34023", "已配对并连接：192.168.1.50:34023", nil
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	watchQRPairingWithOps(ctx, sess, ops, func(u QRPairingUpdate) {
		updates = append(updates, u)
	})

	if pairedAddr != "192.168.1.50:39123" || pairedPass != "PassWord1234" {
		t.Fatalf("unexpected pair invocation: addr=%q pass=%q", pairedAddr, pairedPass)
	}
	if len(updates) < 3 {
		t.Fatalf("expected waiting -> found -> connected updates, got %+v", updates)
	}
	if updates[0].State != QRPairingWaiting || len(updates[0].ConnectServices) != 1 {
		t.Fatalf("expected initial waiting update with connect cache, got %+v", updates[0])
	}
	if updates[1].State != QRPairingFound {
		t.Fatalf("expected found update, got %+v", updates[1])
	}
	last := updates[len(updates)-1]
	if last.State != QRPairingConnected || last.ConnectedAddr != "192.168.1.50:34023" {
		t.Fatalf("expected connected final update, got %+v", last)
	}
}

func TestWatchQRPairingTransientErrorExpiryAndCancel(t *testing.T) {
	sess, err := NewQRPairingSessionWithCreds("studio-retry12345", "SecretPass99")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Transient errors recover and reach paired-only state.
	var calls atomic.Int32
	var gotStates []QRPairingState
	watchQRPairingWithOps(context.Background(), sess, qrPairingOps{
		pollInterval: 5 * time.Millisecond,
		queryMDNS: func(ctx context.Context) ([]MDNSService, []MDNSService, error) {
			n := calls.Add(1)
			if n <= 2 {
				return nil, nil, errors.New("temporary mdns hiccup")
			}
			return nil, []MDNSService{{Name: sess.ServiceName, Type: "_adb-tls-pairing._tcp", Address: "192.168.1.50:38000"}}, nil
		},
		pair: func(ctx context.Context, addr, password string) (string, string, error) {
			return "", "配对成功，请点击「扫描无线设备」或输入连接端口。", nil
		},
	}, func(u QRPairingUpdate) {
		gotStates = append(gotStates, u.State)
	})
	if len(gotStates) != 2 || gotStates[0] != QRPairingFound || gotStates[1] != QRPairingPairedOnly {
		t.Fatalf("expected recovery to [found, paired_only], got %v", gotStates)
	}

	// 2. Deadline exceeded emits QRPairingExpired.
	expCtx, expCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer expCancel()
	var expState QRPairingState
	watchQRPairingWithOps(expCtx, sess, qrPairingOps{
		pollInterval: 5 * time.Millisecond,
		queryMDNS: func(ctx context.Context) ([]MDNSService, []MDNSService, error) {
			return nil, nil, nil
		},
		pair: func(ctx context.Context, addr, password string) (string, string, error) {
			return "", "", nil
		},
	}, func(u QRPairingUpdate) {
		expState = u.State
	})
	if expState != QRPairingExpired {
		t.Fatalf("expected QRPairingExpired on timeout, got %q", expState)
	}

	// 3. Explicit cancel emits nothing.
	canCtx, canCancel := context.WithCancel(context.Background())
	var cancelEvents int
	watchQRPairingWithOps(canCtx, sess, qrPairingOps{
		pollInterval: 5 * time.Millisecond,
		queryMDNS: func(ctx context.Context) ([]MDNSService, []MDNSService, error) {
			canCancel()
			return nil, nil, nil
		},
		pair: func(ctx context.Context, addr, password string) (string, string, error) {
			return "", "", nil
		},
	}, func(u QRPairingUpdate) {
		cancelEvents++
	})
	if cancelEvents != 0 {
		t.Fatalf("expected 0 events on explicit cancel, got %d", cancelEvents)
	}

	// 4. Missing adb.exe fails immediately without retries.
	var fatalCalls atomic.Int32
	var fatalUpdate QRPairingUpdate
	watchQRPairingWithOps(context.Background(), sess, qrPairingOps{
		pollInterval: 5 * time.Millisecond,
		queryMDNS: func(ctx context.Context) ([]MDNSService, []MDNSService, error) {
			fatalCalls.Add(1)
			return nil, nil, errors.New("未找到 adb.exe")
		},
		pair: func(ctx context.Context, addr, password string) (string, string, error) {
			return "", "", nil
		},
	}, func(u QRPairingUpdate) {
		fatalUpdate = u
	})
	if fatalCalls.Load() != 1 || fatalUpdate.State != QRPairingFailed {
		t.Fatalf("expected immediate failure on missing adb.exe, calls=%d update=%+v", fatalCalls.Load(), fatalUpdate)
	}
}
