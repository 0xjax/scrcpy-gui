package scrcpy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

// ConnectedDevice describes a single online ADB device reported by `adb devices -l`.
type ConnectedDevice struct {
	Serial     string `json:"serial"`
	State      string `json:"state"`
	Model      string `json:"model"`
	IsWireless bool   `json:"isWireless"`
	Label      string `json:"label"`
	Address    string `json:"address,omitempty"`
}

func normalizeADBSerial(serial string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(serial)), ".")
}

func isMDNSSerial(serial string) bool {
	norm := normalizeADBSerial(serial)
	return strings.HasSuffix(norm, "._adb-tls-connect._tcp") || strings.HasSuffix(norm, "._adb._tcp")
}

func canonicalMDNSSerial(svc MDNSService) string {
	name := strings.ToLower(strings.TrimSpace(svc.Name))
	svcType := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(svc.Type)), ".")
	if name == "" || svcType == "" {
		return ""
	}
	return name + "." + svcType
}

func hasAnyMDNSDevice(devices []ConnectedDevice) bool {
	for _, d := range devices {
		if isMDNSSerial(d.Serial) {
			return true
		}
	}
	return false
}

// ExtractOfflineWirelessSerials parses `adb devices -l` stdout and returns wireless serials stuck in `offline` state.
func ExtractOfflineWirelessSerials(output string) []string {
	var out []string
	seen := make(map[string]struct{})
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" ||
			strings.HasPrefix(strings.ToLower(line), "list of devices") ||
			strings.HasPrefix(line, "* ") {
			continue
		}
		tokens := strings.Fields(line)
		if len(tokens) < 2 {
			continue
		}
		serial := tokens[0]
		state := tokens[1]
		if !strings.EqualFold(state, "offline") {
			continue
		}
		if !isMDNSSerial(serial) && !strings.Contains(serial, ":") {
			continue
		}
		key := normalizeADBSerial(serial)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, serial)
	}
	return out
}

func extractMDNSDeviceID(serial string) string {
	trimmed := strings.TrimSuffix(strings.TrimSpace(serial), ".")
	lower := strings.ToLower(trimmed)
	var prefix string
	switch {
	case strings.HasSuffix(lower, "._adb-tls-connect._tcp"):
		prefix = trimmed[:len(trimmed)-len("._adb-tls-connect._tcp")]
	case strings.HasSuffix(lower, "._adb._tcp"):
		prefix = trimmed[:len(trimmed)-len("._adb._tcp")]
	default:
		prefix = trimmed
	}
	if len(prefix) > 4 && strings.EqualFold(prefix[:4], "adb-") {
		rest := prefix[4:]
		if lastDash := strings.LastIndexByte(rest, '-'); lastDash > 0 {
			return rest[:lastDash]
		}
		return rest
	}
	return prefix
}

// FormatDeviceSubtitle returns a concise secondary identifier (LAN endpoint, short mDNS ID, or serial) for multi-device lists.
func FormatDeviceSubtitle(d ConnectedDevice) string {
	if addr := strings.TrimSpace(d.Address); addr != "" {
		return addr
	}
	serial := strings.TrimSpace(d.Serial)
	if serial == "" {
		return ""
	}
	if isMDNSSerial(serial) {
		if core := extractMDNSDeviceID(serial); core != "" {
			return "mDNS · " + core
		}
		return "mDNS"
	}
	return serial
}

// IsMDNSServiceConnected reports whether an mDNS wireless service is already represented among online ADB devices.
func IsMDNSServiceConnected(devices []ConnectedDevice, svc MDNSService) bool {
	wantMDNS := canonicalMDNSSerial(svc)
	wantAddr := strings.ToLower(strings.TrimSpace(svc.Address))
	if wantMDNS == "" && wantAddr == "" {
		return false
	}
	for _, d := range devices {
		serialNorm := normalizeADBSerial(d.Serial)
		if wantMDNS != "" && serialNorm == wantMDNS {
			return true
		}
		if wantAddr != "" && (serialNorm == wantAddr || strings.ToLower(strings.TrimSpace(d.Address)) == wantAddr) {
			return true
		}
	}
	return false
}

// FindOnlineSerialForEndpoint finds an already-online ADB serial matching targetAddr, preferring native mDNS transports.
func FindOnlineSerialForEndpoint(devices []ConnectedDevice, services []MDNSService, targetAddr string) string {
	wantAddr := strings.ToLower(strings.TrimSpace(targetAddr))
	if wantAddr == "" || len(devices) == 0 {
		return ""
	}
	for _, svc := range services {
		if strings.ToLower(strings.TrimSpace(svc.Address)) != wantAddr {
			continue
		}
		wantMDNS := canonicalMDNSSerial(svc)
		if wantMDNS == "" {
			continue
		}
		for _, d := range devices {
			if normalizeADBSerial(d.Serial) == wantMDNS {
				return d.Serial
			}
		}
	}
	for _, d := range devices {
		if isMDNSSerial(d.Serial) && strings.ToLower(strings.TrimSpace(d.Address)) == wantAddr {
			return d.Serial
		}
	}
	for _, d := range devices {
		if normalizeADBSerial(d.Serial) == wantAddr {
			return d.Serial
		}
	}
	return ""
}

// MDNSService describes an ADB mDNS service advertised on the local network.
type MDNSService struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Address string `json:"address"`
}

func adbArgs(serial string, args ...string) []string {
	clean := strings.TrimSpace(serial)
	if clean == "" {
		return args
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, "-s", clean)
	out = append(out, args...)
	return out
}

const (
	adbTCPKeepaliveEnvKey  = "ADB_TCP_KEEPALIVE_INTERVAL"
	defaultADBTCPKeepalive = "15"
)

// BuildADBProcessEnv returns a subprocess environment with ADB_TCP_KEEPALIVE_INTERVAL
// defaulted to 15s (allowing ~165s across screen-off Wi-Fi sleep instead of AOSP's 11s cliff)
// unless the caller or host environment already specifies a non-empty value.
func BuildADBProcessEnv(base []string, extra map[string]string) []string {
	hasKeepalive := false
	for k, v := range extra {
		if strings.EqualFold(strings.TrimSpace(k), adbTCPKeepaliveEnvKey) && strings.TrimSpace(v) != "" {
			hasKeepalive = true
			break
		}
	}
	if !hasKeepalive {
		for _, entry := range base {
			if k, v, ok := strings.Cut(entry, "="); ok &&
				strings.EqualFold(strings.TrimSpace(k), adbTCPKeepaliveEnvKey) &&
				strings.TrimSpace(v) != "" {
				hasKeepalive = true
				break
			}
		}
	}
	overrides := make(map[string]string, len(extra)+1)
	for k, v := range extra {
		overrides[k] = v
	}
	if !hasKeepalive {
		overrides[adbTCPKeepaliveEnvKey] = defaultADBTCPKeepalive
	}
	return mergeProcessEnv(base, overrides)
}

func runADBCommand(ctx context.Context, p *paths.Paths, timeout time.Duration, args ...string) (CommandResult, error) {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return CommandResult{ExitCode: -1}, errors.New("未找到 adb.exe")
	}
	res := RunCommandCapture(ctx, adbExe, args, filepath.Dir(adbExe), timeout)
	if res.TimedOut {
		return res, errors.New("ADB 命令执行超时。")
	}
	return res, nil
}

func runADBShellAction(ctx context.Context, p *paths.Paths, serial string, timeout time.Duration, failMsg string, shellArgs ...string) error {
	args := make([]string, 0, len(shellArgs)+1)
	args = append(args, "shell")
	args = append(args, shellArgs...)
	res, err := runADBCommand(ctx, p, timeout, adbArgs(serial, args...)...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return errors.New(msg)
		}
		return errors.New(failMsg)
	}
	return nil
}

// ParseMDNSServicesOutput parses `adb mdns services` stdout and keeps connectable endpoints.
func ParseMDNSServicesOutput(output string) []MDNSService {
	var out []MDNSService
	seen := make(map[string]struct{})
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" ||
			strings.HasPrefix(strings.ToLower(line), "list of discovered") ||
			strings.HasPrefix(line, "* ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		svcType := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(fields[1])), ".")
		addr := strings.TrimSpace(fields[2])
		if svcType != "_adb-tls-connect._tcp" && svcType != "_adb._tcp" {
			continue
		}
		if addr == "" {
			continue
		}
		key := strings.ToLower(addr)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, MDNSService{
			Name:    name,
			Type:    strings.TrimSpace(fields[1]),
			Address: addr,
		})
	}
	return out
}

// ParseMDNSPairingServicesOutput parses `adb mdns services` stdout and keeps `_adb-tls-pairing._tcp` endpoints.
func ParseMDNSPairingServicesOutput(output string) []MDNSService {
	var out []MDNSService
	seen := make(map[string]struct{})
	lines := strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" ||
			strings.HasPrefix(strings.ToLower(line), "list of discovered") ||
			strings.HasPrefix(line, "* ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		svcType := normalizeMDNSServiceType(fields[1])
		addr := strings.TrimSpace(fields[2])
		if svcType != "_adb-tls-pairing._tcp" || name == "" || addr == "" {
			continue
		}
		key := strings.ToLower(name) + "@" + strings.ToLower(addr)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, MDNSService{
			Name:    name,
			Type:    strings.TrimSpace(fields[1]),
			Address: addr,
		})
	}
	return out
}

// QueryMDNSServicesAll runs `adb mdns services` once and returns both connectable and pairing endpoints.
func QueryMDNSServicesAll(ctx context.Context, p *paths.Paths) ([]MDNSService, []MDNSService, error) {
	res, err := runADBCommand(ctx, p, 2500*time.Millisecond, "mdns", "services")
	if err != nil {
		return nil, nil, err
	}
	if res.ExitCode != 0 {
		lower := strings.ToLower(strings.TrimSpace(res.Output))
		if strings.Contains(lower, "mdns") && (strings.Contains(lower, "disabled") || strings.Contains(lower, "not supported") || strings.Contains(lower, "error")) {
			return nil, nil, errors.New("ADB 局域网发现不可用，请改用「配对码」配对。")
		}
		return nil, nil, errors.New("查询局域网无线调试服务失败。")
	}
	return ParseMDNSServicesOutput(res.Output), ParseMDNSPairingServicesOutput(res.Output), nil
}

// QueryMDNSServices runs `adb mdns services` and returns discovered connectable wireless endpoints.
func QueryMDNSServices(ctx context.Context, p *paths.Paths) []MDNSService {
	connect, _, err := QueryMDNSServicesAll(ctx, p)
	if err != nil {
		return nil
	}
	return connect
}

// NormalizeWirelessAddr validates a wireless ADB address and appends defaultPort when omitted.
func NormalizeWirelessAddr(raw string, defaultPort string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("请输入设备 IP 与端口。")
	}
	if strings.ContainsAny(s, " \t\r\n;|&$`'\"\\<>()") {
		return "", errors.New("无线地址包含非法字符。")
	}

	var host, portStr string
	if strings.Contains(s, ":") {
		var err error
		host, portStr, err = net.SplitHostPort(s)
		if err != nil {
			return "", errors.New("无线地址格式无效，请使用 IP:端口 格式。")
		}
		host = strings.TrimSpace(host)
		if host == "" {
			return "", errors.New("设备 IP 或主机名不能为空。")
		}
	} else {
		host = s
		portStr = strings.TrimSpace(defaultPort)
		if portStr == "" {
			return "", errors.New("请填写端口号（例如 192.168.1.50:37123）。")
		}
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("端口号无效（需在 1-65535 之间）。")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// IsValidPairingCode reports whether code is a 4-8 digit Android wireless debugging pairing code.
func IsValidPairingCode(code string) bool {
	s := strings.TrimSpace(code)
	if len(s) < 4 || len(s) > 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isUsableDeviceIPv4(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	ip4 := ip.To4()
	if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
		return ""
	}
	return ip4.String()
}

// ParseDeviceIPv4 extracts a usable LAN IPv4 address from `ip route` or `ip addr` shell outputs.
func ParseDeviceIPv4(routeOut, addrOut string) string {
	routeLines := strings.FieldsFunc(routeOut, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, line := range routeLines {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "src" {
				if ip := isUsableDeviceIPv4(fields[i+1]); ip != "" {
					return ip
				}
			}
		}
	}

	addrLines := strings.FieldsFunc(addrOut, func(r rune) bool { return r == '\r' || r == '\n' })
	for _, line := range addrLines {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "inet" {
				ipPart, _, _ := strings.Cut(fields[i+1], "/")
				if ip := isUsableDeviceIPv4(ipPart); ip != "" {
					return ip
				}
			}
		}
	}
	return ""
}

// ErrWirelessPortClosed indicates the target phone's wireless ADB port actively refused connection.
var ErrWirelessPortClosed = errors.New("手机无线调试端口已关闭，请在手机重新开启无线调试或插线重连。")

func isRefusedADBOutput(output string) bool {
	lower := strings.ToLower(strings.TrimSpace(output))
	return strings.Contains(lower, "actively refused") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "(10061)")
}

func formatWirelessConnectError(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case isRefusedADBOutput(lower):
		return ErrWirelessPortClosed.Error()
	case strings.Contains(lower, "timed out") || strings.Contains(lower, "timeout") || strings.Contains(lower, "(10060)"):
		return "连接超时，请确认手机与电脑在同一局域网且无线调试已开启。"
	case strings.Contains(lower, "no route to host") ||
		strings.Contains(lower, "network is unreachable") ||
		strings.Contains(lower, "host is down") ||
		strings.Contains(lower, "(10065)") ||
		strings.Contains(lower, "(10051)"):
		return "无法访问手机网络地址，请检查局域网连接或 IP 是否变更。"
	case strings.Contains(lower, "failed to authenticate") || strings.Contains(lower, "unauthorized"):
		return "无线调试未完成配对授权，请先使用配对码完成配对。"
	default:
		return "无线连接失败，请确认手机已开启无线调试并核对端口。"
	}
}

func formatWirelessPairError(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(lower, "wrong password") || strings.Contains(lower, "authentication"):
		return "配对失败，请核对配对码是否过期或输入错误。"
	case isRefusedADBOutput(lower):
		return "手机配对窗口已关闭，请在手机重新打开「使用配对码配对设备」。"
	case strings.Contains(lower, "timed out") || strings.Contains(lower, "timeout") || strings.Contains(lower, "(10060)"):
		return "配对超时，请确认手机与电脑在同一局域网。"
	default:
		return "无线配对失败，请核对配对地址与配对码。"
	}
}

// ParseADBConnectResult interprets `adb connect` output (which can exit 0 on connection failures).
func ParseADBConnectResult(output string, exitCode int) (bool, string) {
	trimmed := strings.TrimSpace(output)
	lower := strings.ToLower(trimmed)
	failed := exitCode != 0 ||
		strings.Contains(lower, "cannot connect") ||
		strings.Contains(lower, "failed to connect") ||
		strings.Contains(lower, "unable to connect") ||
		strings.Contains(lower, "timed out") ||
		isRefusedADBOutput(lower)

	if !failed && (strings.Contains(lower, "connected to") || strings.Contains(lower, "already connected to")) {
		return true, trimmed
	}
	return false, formatWirelessConnectError(trimmed)
}

// ParseADBPairResult interprets `adb pair` output.
func ParseADBPairResult(output string, exitCode int) (bool, string) {
	trimmed := strings.TrimSpace(output)
	lower := strings.ToLower(trimmed)
	if exitCode == 0 && strings.Contains(lower, "successfully paired") {
		return true, trimmed
	}
	return false, formatWirelessPairError(trimmed)
}

// CheckDeviceAlive probes `adb [-s serial] shell true` as an end-to-end keepalive heartbeat
// so idle wireless ADB sessions refresh NAT/socket state without waking the phone screen.
func CheckDeviceAlive(ctx context.Context, p *paths.Paths, serial string) bool {
	res, err := runADBCommand(ctx, p, 6*time.Second, adbArgs(serial, "shell", "true")...)
	return err == nil && res.ExitCode == 0
}

// ConnectWireless connects to a wireless ADB endpoint (`ip:port`, defaulting to 5555).
func ConnectWireless(ctx context.Context, p *paths.Paths, rawAddr string) (string, error) {
	return connectWirelessWithServices(ctx, p, rawAddr, nil)
}

func connectWirelessWithServices(ctx context.Context, p *paths.Paths, rawAddr string, knownServices []MDNSService) (string, error) {
	addr, err := NormalizeWirelessAddr(rawAddr, "5555")
	if err != nil {
		return "", err
	}

	// Avoid creating a duplicate ip:port transport when an mDNS or direct channel for this endpoint is already online.
	if devRes, devErr := runADBCommand(ctx, p, 2500*time.Millisecond, "devices", "-l"); devErr == nil && devRes.ExitCode == 0 {
		st := ParseDeviceStatusOutput(devRes.Output)
		if st.State == StateConnected {
			services := knownServices
			if len(services) == 0 && hasAnyMDNSDevice(st.Devices) {
				services = QueryMDNSServices(ctx, p)
			}
			if existing := FindOnlineSerialForEndpoint(st.Devices, services, addr); existing != "" {
				return addr, nil
			}
		}
	}

	res, err := runADBCommand(ctx, p, 6*time.Second, "connect", addr)
	if err != nil {
		return addr, err
	}
	ok, msg := ParseADBConnectResult(res.Output, res.ExitCode)
	if !ok {
		if isRefusedADBOutput(res.Output) {
			return addr, ErrWirelessPortClosed
		}
		return addr, errors.New(msg)
	}
	return addr, nil
}

// PairWireless pairs using Android 11+ wireless debugging pairing code and attempts mDNS auto-connect.
func PairWireless(ctx context.Context, p *paths.Paths, rawAddr, code string) (string, string, error) {
	addr, err := NormalizeWirelessAddr(rawAddr, "")
	if err != nil {
		return "", "", err
	}
	cleanCode := strings.TrimSpace(code)
	if !IsValidPairingCode(cleanCode) {
		return "", "", errors.New("请输入 4–8 位数字配对码。")
	}
	return pairAndConnectWireless(ctx, p, addr, cleanCode, false)
}

func pairAndConnectWireless(ctx context.Context, p *paths.Paths, addr, password string, retryRefused bool) (string, string, error) {
	res, err := runADBCommand(ctx, p, 10*time.Second, "pair", addr, password)
	if err != nil {
		return "", "", err
	}
	ok, pairMsg := ParseADBPairResult(res.Output, res.ExitCode)
	if !ok && retryRefused && isRefusedADBOutput(res.Output) {
		select {
		case <-time.After(350 * time.Millisecond):
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
		res, err = runADBCommand(ctx, p, 10*time.Second, "pair", addr, password)
		if err != nil {
			return "", "", err
		}
		ok, pairMsg = ParseADBPairResult(res.Output, res.ExitCode)
	}
	if !ok {
		return "", "", errors.New(pairMsg)
	}

	pairedHost, _, _ := net.SplitHostPort(addr)
	const maxDiscoverAttempts = 3
	for attempt := 0; attempt < maxDiscoverAttempts; attempt++ {
		waitDur := 500 * time.Millisecond
		if attempt > 0 {
			waitDur = 700 * time.Millisecond
		}
		select {
		case <-time.After(waitDur):
		case <-ctx.Done():
			return "", pairMsg, ctx.Err()
		}

		services := PrioritizeMDNSServicesForHost(QueryMDNSServices(ctx, p), pairedHost)
		for i := 0; i < len(services) && i < 3; i++ {
			if connectedAddr, connErr := connectWirelessWithServices(ctx, p, services[i].Address, services); connErr == nil {
				return connectedAddr, "已配对并连接：" + connectedAddr, nil
			}
		}
	}
	return "", "配对成功，请点击「扫描无线设备」或输入连接端口。", nil
}

// EnableTCPIP switches a USB-connected device to TCP/IP port 5555 and connects to its Wi-Fi IP.
func EnableTCPIP(ctx context.Context, p *paths.Paths, usbSerial string) (string, error) {
	serial := strings.TrimSpace(usbSerial)
	if serial == "" {
		devRes, err := runADBCommand(ctx, p, 4*time.Second, "devices", "-l")
		if err != nil {
			return "", err
		}
		st := ParseDeviceStatusOutput(devRes.Output)
		for _, d := range st.Devices {
			if !d.IsWireless {
				serial = d.Serial
				break
			}
		}
		if serial == "" {
			return "", errors.New("请先通过 USB 数据线连接手机。")
		}
	}

	routeRes, _ := runADBCommand(ctx, p, 3*time.Second, adbArgs(serial, "shell", "ip", "route")...)
	addrRes, _ := runADBCommand(ctx, p, 3*time.Second, adbArgs(serial, "shell", "ip", "-f", "inet", "addr", "show", "wlan0")...)
	ip := ParseDeviceIPv4(routeRes.Output, addrRes.Output)

	tcpRes, err := runADBCommand(ctx, p, 6*time.Second, adbArgs(serial, "tcpip", "5555")...)
	if err != nil {
		return "", err
	}
	if tcpRes.ExitCode != 0 {
		if msg := strings.TrimSpace(tcpRes.Output); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("开启无线 5555 端口失败。")
	}
	if ip == "" {
		return "", errors.New("已开启 5555 端口，但未检测到手机 Wi-Fi IP，请确认手机连入局域网后手动连接。")
	}

	select {
	case <-time.After(800 * time.Millisecond):
	case <-ctx.Done():
		return "", ctx.Err()
	}

	return ConnectWireless(ctx, p, ip+":5555")
}

// ExpandNotifications expands the notification panel on the device.
func ExpandNotifications(ctx context.Context, p *paths.Paths, serial string) error {
	return runADBShellAction(ctx, p, serial, 4*time.Second, "展开通知栏失败。", "cmd", "statusbar", "expand-notifications")
}

// ExpandQuickSettings expands the notification & quick settings panel on the device.
func ExpandQuickSettings(ctx context.Context, p *paths.Paths, serial string) error {
	return runADBShellAction(ctx, p, serial, 4*time.Second, "展开快捷设置失败。", "cmd", "statusbar", "expand-settings")
}

// GetDNDEnabled queries Android global `zen_mode` to determine whether Do Not Disturb is active.
func GetDNDEnabled(ctx context.Context, p *paths.Paths, serial string) (bool, error) {
	res, err := runADBCommand(ctx, p, 3*time.Second, adbArgs(serial, "shell", "settings", "get", "global", "zen_mode")...)
	if err != nil {
		return false, err
	}
	if res.ExitCode != 0 {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return false, errors.New(msg)
		}
		return false, errors.New("读取勿扰状态失败。")
	}
	val := strings.TrimSpace(res.Output)
	if val == "" || val == "0" || strings.EqualFold(val, "null") {
		return false, nil
	}
	n, convErr := strconv.Atoi(val)
	if convErr != nil {
		return false, fmt.Errorf("无法解析勿扰状态：%s", val)
	}
	return n != 0, nil
}

// SetDNDEnabled enables (`priority`) or disables (`off`) Do Not Disturb mode via ADB.
func SetDNDEnabled(ctx context.Context, p *paths.Paths, serial string, enabled bool) error {
	mode := "off"
	if enabled {
		mode = "priority"
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "切换勿扰模式失败。", "cmd", "notification", "set_dnd", mode)
}

// SleepDevice sends idempotent KEYCODE_SLEEP (223) so it never wakes an already sleeping phone.
func SleepDevice(ctx context.Context, p *paths.Paths, serial string) error {
	return runADBShellAction(ctx, p, serial, 4*time.Second, "发送锁屏休眠失败。", "input", "keyevent", "223")
}

func isADBTransportFailure(lower string) bool {
	return strings.Contains(lower, "device offline") ||
		strings.Contains(lower, "device not found") ||
		(strings.Contains(lower, "device ") && strings.Contains(lower, "not found")) ||
		strings.Contains(lower, "no devices") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "protocol fault") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "cannot connect") ||
		strings.Contains(lower, "more than one device")
}

// EvaluateStopAppResult classifies the result of `adb shell am stop-app <pkg>`.
// It returns (succeeded, shouldFallbackToForceStop):
//   - succeeded: `am stop-app` completed cleanly without setting FLAG_STOPPED.
//   - shouldFallbackToForceStop: the device/ROM does not support or permit `am stop-app`
//     (e.g. Android 12 or older), so the caller should fall back to `am force-stop`.
func EvaluateStopAppResult(output string, exitCode int) (bool, bool) {
	lower := strings.ToLower(strings.TrimSpace(output))
	if isADBTransportFailure(lower) {
		return false, false
	}
	hasFailureOutput := strings.Contains(lower, "unknown command") ||
		strings.Contains(lower, "invalid command") ||
		strings.Contains(lower, "no shell command") ||
		strings.Contains(lower, "permission denial") ||
		strings.Contains(lower, "securityexception") ||
		strings.Contains(lower, "exception") ||
		strings.Contains(lower, "error:") ||
		strings.Contains(lower, "usage:")
	if exitCode == 0 && !hasFailureOutput {
		return true, false
	}
	return false, true
}

// ForceStopApp stops the Android package's running processes and services.
// On Android 13+ (API 33+) it prefers `am stop-app` so the package does not enter
// FLAG_STOPPED (which disables Android 15+ home-screen widgets, triggers OriginOS
// widget scaling regressions on restore, and cancels scheduled alarms/jobs), falling
// back to `am force-stop` only when `am stop-app` is unavailable or denied.
func ForceStopApp(ctx context.Context, p *paths.Paths, serial, pkg string) error {
	cleanPkg := strings.TrimSpace(pkg)
	if !IsValidPackageName(cleanPkg) {
		return errors.New("无效的应用包名。")
	}
	res, err := runADBCommand(ctx, p, 4*time.Second, adbArgs(serial, "shell", "am", "stop-app", cleanPkg)...)
	if err != nil {
		return err
	}
	ok, fallback := EvaluateStopAppResult(res.Output, res.ExitCode)
	if ok {
		return nil
	}
	if !fallback {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return errors.New(msg)
		}
		return errors.New("停止手机后台应用失败。")
	}
	return runADBShellAction(ctx, p, serial, 4*time.Second, "停止手机后台应用失败。", "am", "force-stop", cleanPkg)
}

// ParseInstalledPackagesOutput parses `adb shell pm list packages` output into a lowercase package set.
func ParseInstalledPackagesOutput(output string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, raw := range strings.FieldsFunc(output, func(r rune) bool { return r == '\r' || r == '\n' }) {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		pkg := strings.TrimSpace(strings.TrimPrefix(line, "package:"))
		if !IsValidPackageName(pkg) {
			continue
		}
		out[strings.ToLower(pkg)] = struct{}{}
	}
	return out
}

// QueryInstalledPackages queries the connected device's currently installed packages via `adb shell pm list packages`.
func QueryInstalledPackages(ctx context.Context, p *paths.Paths, serial string) (map[string]struct{}, error) {
	res, err := runADBCommand(ctx, p, 5*time.Second, adbArgs(serial, "shell", "pm", "list", "packages")...)
	if err != nil {
		return nil, err
	}
	if res.TimedOut {
		return nil, errors.New("读取已安装应用列表超时。")
	}
	if res.ExitCode != 0 {
		if msg := strings.TrimSpace(res.Output); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, errors.New("未能读取手机已安装应用列表。")
	}
	pkgs := ParseInstalledPackagesOutput(res.Output)
	if len(pkgs) == 0 {
		return nil, errors.New("未能读取手机已安装应用列表。")
	}
	return pkgs, nil
}
