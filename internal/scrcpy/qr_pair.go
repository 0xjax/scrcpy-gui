package scrcpy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

const (
	qrServicePrefix     = "studio-"
	qrServiceTokenLen   = 10
	qrPasswordLen       = 12
	qrServiceAlphabet   = "abcdefghijklmnopqrstuvwxyz0123456789"
	qrPasswordAlphabet  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	defaultQRPollPeriod = 600 * time.Millisecond
)

// QRPairingSession holds generated credentials and the encoded QR matrix
// for an Android 11+ wireless debugging QR pairing flow.
type QRPairingSession struct {
	ServiceName string
	Password    string
	Payload     string
	Size        int
	Modules     []bool
}

// Black reports whether module (x, y) is dark. Out-of-bounds coordinates return false.
func (s *QRPairingSession) Black(x, y int) bool {
	if s == nil || x < 0 || y < 0 || x >= s.Size || y >= s.Size {
		return false
	}
	idx := y*s.Size + x
	if idx < 0 || idx >= len(s.Modules) {
		return false
	}
	return s.Modules[idx]
}

// FormatQRPairingPayload formats Android 11+ wireless debugging QR payload:
// `WIFI:T:ADB;S:<serviceName>;P:<password>;;`.
func FormatQRPairingPayload(serviceName, password string) string {
	return fmt.Sprintf("WIFI:T:ADB;S:%s;P:%s;;", strings.TrimSpace(serviceName), strings.TrimSpace(password))
}

func randomAlphabetToken(length int, alphabet string) (string, error) {
	if length <= 0 || len(alphabet) == 0 {
		return "", errors.New("无效的随机令牌参数")
	}
	maxIdx := big.NewInt(int64(len(alphabet)))
	var b strings.Builder
	b.Grow(length)
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String(), nil
}

// NewQRPairingSession generates fresh random credentials and encodes the Android ADB QR matrix.
func NewQRPairingSession() (*QRPairingSession, error) {
	svcSuffix, err := randomAlphabetToken(qrServiceTokenLen, qrServiceAlphabet)
	if err != nil {
		return nil, fmt.Errorf("生成配对服务名失败：%w", err)
	}
	password, err := randomAlphabetToken(qrPasswordLen, qrPasswordAlphabet)
	if err != nil {
		return nil, fmt.Errorf("生成配对密码失败：%w", err)
	}
	return NewQRPairingSessionWithCreds(qrServicePrefix+svcSuffix, password)
}

// NewQRPairingSessionWithCreds encodes an ADB QR pairing session with explicit credentials.
func NewQRPairingSessionWithCreds(serviceName, password string) (*QRPairingSession, error) {
	cleanService := strings.TrimSpace(serviceName)
	cleanPass := strings.TrimSpace(password)
	if cleanService == "" || cleanPass == "" {
		return nil, errors.New("配对服务名与密码不能为空。")
	}
	if strings.ContainsAny(cleanService, ";:\\,\r\n\t ") || strings.ContainsAny(cleanPass, ";:\\,\r\n\t ") {
		return nil, errors.New("配对凭据包含非法字符。")
	}
	payload := FormatQRPairingPayload(cleanService, cleanPass)
	// Use Low ECC + optimal ISO/IEC 18004 8-mask selection (matching upstream `adb pair --qr`),
	// keeping the payload in Version 3 (29x29) for larger, cleaner modules on desktop screens.
	code, err := qrcode.New(payload, qrcode.Low)
	if err != nil {
		return nil, fmt.Errorf("生成二维码失败：%w", err)
	}
	code.DisableBorder = true
	bmp := code.Bitmap()
	size := len(bmp)
	modules := make([]bool, size*size)
	for y := 0; y < size; y++ {
		row := bmp[y]
		for x := 0; x < size && x < len(row); x++ {
			modules[y*size+x] = row[x]
		}
	}
	return &QRPairingSession{
		ServiceName: cleanService,
		Password:    cleanPass,
		Payload:     payload,
		Size:        size,
		Modules:     modules,
	}, nil
}

// QRPairingState describes the lifecycle stage of a QR pairing watcher.
type QRPairingState string

const (
	QRPairingWaiting    QRPairingState = "waiting"
	QRPairingFound      QRPairingState = "found"
	QRPairingConnected  QRPairingState = "connected"
	QRPairingPairedOnly QRPairingState = "paired_only"
	QRPairingExpired    QRPairingState = "expired"
	QRPairingFailed     QRPairingState = "failed"
)

// QRPairingUpdate reports progress or completion from WatchQRPairing.
type QRPairingUpdate struct {
	State           QRPairingState
	Message         string
	ConnectedAddr   string
	ConnectServices []MDNSService
	Err             error
}

type qrPairingOps struct {
	queryMDNS    func(ctx context.Context) ([]MDNSService, []MDNSService, error)
	pair         func(ctx context.Context, addr, password string) (string, string, error)
	pollInterval time.Duration
}

func normalizeMDNSServiceType(raw string) string {
	t := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	t = strings.TrimSuffix(t, ".local")
	return t
}

func isIPv4Endpoint(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.To4() != nil
}

// FindQRPairingService locates an `_adb-tls-pairing._tcp` mDNS entry matching serviceName,
// preferring IPv4 endpoints when both IPv4 and IPv6 records are advertised.
func FindQRPairingService(services []MDNSService, serviceName string) (MDNSService, bool) {
	want := strings.TrimSpace(serviceName)
	if want == "" {
		return MDNSService{}, false
	}
	var fallback MDNSService
	foundFallback := false
	for _, svc := range services {
		if normalizeMDNSServiceType(svc.Type) != "_adb-tls-pairing._tcp" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(svc.Name), want) || strings.TrimSpace(svc.Address) == "" {
			continue
		}
		if isIPv4Endpoint(svc.Address) {
			return svc, true
		}
		if !foundFallback {
			fallback = svc
			foundFallback = true
		}
	}
	if foundFallback {
		return fallback, true
	}
	return MDNSService{}, false
}

// PrioritizeMDNSServicesForHost returns a copy of services with endpoints matching host placed first.
func PrioritizeMDNSServicesForHost(services []MDNSService, host string) []MDNSService {
	cleanHost := strings.TrimSpace(host)
	if cleanHost == "" || len(services) <= 1 {
		out := make([]MDNSService, len(services))
		copy(out, services)
		return out
	}
	matched := make([]MDNSService, 0, len(services))
	others := make([]MDNSService, 0, len(services))
	for _, svc := range services {
		h, _, err := net.SplitHostPort(strings.TrimSpace(svc.Address))
		if err == nil && strings.EqualFold(strings.TrimSpace(h), cleanHost) {
			matched = append(matched, svc)
		} else {
			others = append(others, svc)
		}
	}
	return append(matched, others...)
}

// PairWirelessQR pairs with a device discovered from QR mDNS broadcast and attempts auto-connect.
func PairWirelessQR(ctx context.Context, p *paths.Paths, rawAddr, password string) (string, string, error) {
	addr, err := NormalizeWirelessAddr(rawAddr, "")
	if err != nil {
		return "", "", err
	}
	cleanPass := strings.TrimSpace(password)
	if cleanPass == "" {
		return "", "", errors.New("二维码配对密码无效，请刷新二维码重试。")
	}
	return pairAndConnectWireless(ctx, p, addr, cleanPass, true)
}

// WatchQRPairing polls `adb mdns services` until the phone advertises the session's
// `_adb-tls-pairing._tcp` service, then automatically pairs and connects.
func WatchQRPairing(ctx context.Context, p *paths.Paths, session *QRPairingSession, onUpdate func(QRPairingUpdate)) {
	ops := qrPairingOps{
		queryMDNS: func(qctx context.Context) ([]MDNSService, []MDNSService, error) {
			return QueryMDNSServicesAll(qctx, p)
		},
		pair: func(pctx context.Context, addr, password string) (string, string, error) {
			return PairWirelessQR(pctx, p, addr, password)
		},
		pollInterval: defaultQRPollPeriod,
	}
	watchQRPairingWithOps(ctx, session, ops, onUpdate)
}

func watchQRPairingWithOps(ctx context.Context, session *QRPairingSession, ops qrPairingOps, onUpdate func(QRPairingUpdate)) {
	emit := func(u QRPairingUpdate) {
		if onUpdate != nil {
			onUpdate(u)
		}
	}
	if session == nil || strings.TrimSpace(session.ServiceName) == "" || strings.TrimSpace(session.Password) == "" {
		err := errors.New("二维码配对会话无效，请点击刷新重试。")
		emit(QRPairingUpdate{State: QRPairingFailed, Message: err.Error(), Err: err})
		return
	}
	pollInterval := ops.pollInterval
	if pollInterval <= 0 {
		pollInterval = defaultQRPollPeriod
	}

	const maxConsecutiveQueryErrors = 3
	consecutiveErrors := 0

	checkOnce := func() bool {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				emit(QRPairingUpdate{
					State:   QRPairingExpired,
					Message: "二维码已过期，请点击「刷新二维码」重新生成。",
				})
			}
			return true
		}

		connectSvcs, pairingSvcs, err := ops.queryMDNS(ctx)
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				emit(QRPairingUpdate{
					State:   QRPairingExpired,
					Message: "二维码已过期，请点击「刷新二维码」重新生成。",
				})
			}
			return true
		}
		if err != nil {
			consecutiveErrors++
			fatal := strings.Contains(err.Error(), "未找到 adb.exe") || strings.Contains(err.Error(), "局域网发现不可用")
			if fatal || consecutiveErrors >= maxConsecutiveQueryErrors {
				emit(QRPairingUpdate{
					State:   QRPairingFailed,
					Message: err.Error(),
					Err:     err,
				})
				return true
			}
			return false
		}
		consecutiveErrors = 0

		svc, found := FindQRPairingService(pairingSvcs, session.ServiceName)
		if !found {
			if len(connectSvcs) > 0 {
				emit(QRPairingUpdate{
					State:           QRPairingWaiting,
					ConnectServices: connectSvcs,
				})
			}
			return false
		}

		emit(QRPairingUpdate{
			State:           QRPairingFound,
			Message:         "已识别手机扫码，正在配对 " + svc.Address + "...",
			ConnectServices: connectSvcs,
		})

		pairCtx, pairCancel := context.WithTimeout(ctx, 18*time.Second)
		defer pairCancel()

		connectedAddr, msg, pairErr := ops.pair(pairCtx, svc.Address, session.Password)
		var afterConnect []MDNSService
		if ctx.Err() == nil {
			if cs, _, qErr := ops.queryMDNS(ctx); qErr == nil && len(cs) > 0 {
				afterConnect = cs
			}
		}
		if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return true
		}
		if pairErr != nil {
			emit(QRPairingUpdate{
				State:           QRPairingFailed,
				Message:         pairErr.Error(),
				ConnectServices: afterConnect,
				Err:             pairErr,
			})
			return true
		}
		if connectedAddr != "" {
			emit(QRPairingUpdate{
				State:           QRPairingConnected,
				Message:         msg,
				ConnectedAddr:   connectedAddr,
				ConnectServices: afterConnect,
			})
			return true
		}
		emit(QRPairingUpdate{
			State:           QRPairingPairedOnly,
			Message:         msg,
			ConnectServices: afterConnect,
		})
		return true
	}

	if checkOnce() {
		return
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				emit(QRPairingUpdate{
					State:   QRPairingExpired,
					Message: "二维码已过期，请点击「刷新二维码」重新生成。",
				})
			}
			return
		case <-ticker.C:
			if checkOnce() {
				return
			}
		}
	}
}
