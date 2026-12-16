package app

import (
	"fmt"
	"strings"

	"github.com/0xjax/scrcpy-gui/internal/config"
	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/scrcpy"
)

const (
	desktopNotifID  = "scrcpy-device-notif"
	permHintNotifID = "scrcpy-perm-hint"
)

// NotifForwardState tracks previously observed device notifications to identify newly arrived
// or updated non-ongoing alerts without spamming on initial connection.
type NotifForwardState struct {
	Serial      string
	Initialized bool
	Seen        map[string]string
}

// DesktopToastSpec describes a formatted desktop notification and its click target.
type DesktopToastSpec struct {
	Title     string
	Body      string
	Silent    bool
	Target    *scrcpy.DeviceNotification
	OpenPanel bool
	IconPath  string
}

// Reset clears baseline notification history for serial.
func (s *NotifForwardState) Reset(serial string) {
	s.Serial = serial
	s.Initialized = false
	s.Seen = nil
}

func notifIdentityKey(n scrcpy.DeviceNotification) string {
	if k := strings.TrimSpace(n.Key); k != "" {
		return k
	}
	return strings.TrimSpace(n.Package) + "|" + strings.TrimSpace(n.Title)
}

func notifFingerprint(n scrcpy.DeviceNotification) string {
	return fmt.Sprintf("%s|%s|%s|%s|%d",
		strings.TrimSpace(n.Title),
		strings.TrimSpace(n.Text),
		strings.TrimSpace(n.SubText),
		strings.TrimSpace(n.FullText),
		n.WhenMs,
	)
}

// Apply updates baseline notification state for serial and returns newly arrived/updated regular
// (non-ongoing) notifications plus the total active regular notification count.
func (s *NotifForwardState) Apply(serial string, items []scrcpy.DeviceNotification) (newlyArrived []scrcpy.DeviceNotification, regularCount int) {
	if s.Serial != serial {
		s.Reset(serial)
	}

	next := make(map[string]string, len(items))
	for _, n := range items {
		if !n.IsOngoing {
			regularCount++
		}
		k := notifIdentityKey(n)
		next[k] = notifFingerprint(n)
	}

	if !s.Initialized {
		s.Seen = next
		s.Initialized = true
		return nil, regularCount
	}

	for _, n := range items {
		if n.IsOngoing {
			continue
		}
		k := notifIdentityKey(n)
		fp := next[k]
		if prev, ok := s.Seen[k]; !ok || prev != fp {
			newlyArrived = append(newlyArrived, n)
		}
	}

	s.Seen = next
	return newlyArrived, regularCount
}

func truncateRunes(raw string, maxRunes int) string {
	clean := strings.TrimSpace(raw)
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// BuildDesktopToastSpec formats newly arrived regular device notifications into a single
// desktop toast payload matched against configured apps and cached icons.
func BuildDesktopToastSpec(newlyArrived []scrcpy.DeviceNotification, apps []config.AppEntry, p *paths.Paths, silent bool) (DesktopToastSpec, bool) {
	return BuildDesktopToastSpecWithCatalog(newlyArrived, apps, nil, p, silent)
}

// BuildDesktopToastSpecWithCatalog formats newly arrived regular device notifications using configured apps,
// cached device catalog names, and both user and cached app icons.
func BuildDesktopToastSpecWithCatalog(newlyArrived []scrcpy.DeviceNotification, apps []config.AppEntry, catalog []scrcpy.DeviceAppItem, p *paths.Paths, silent bool) (DesktopToastSpec, bool) {
	regular := make([]scrcpy.DeviceNotification, 0, len(newlyArrived))
	for _, n := range newlyArrived {
		if !n.IsOngoing {
			regular = append(regular, n)
		}
	}
	if len(regular) == 0 {
		return DesktopToastSpec{}, false
	}

	appByPkg := make(map[string]config.AppEntry, len(apps))
	for _, e := range apps {
		k := strings.ToLower(strings.TrimSpace(e.Package))
		if k != "" {
			if _, exists := appByPkg[k]; !exists {
				appByPkg[k] = e
			}
		}
	}

	catalogNameByPkg := make(map[string]string, len(catalog))
	for _, it := range catalog {
		k := strings.ToLower(strings.TrimSpace(it.Package))
		name := strings.TrimSpace(it.Name)
		if k != "" && name != "" {
			if _, exists := catalogNameByPkg[k]; !exists {
				catalogNameByPkg[k] = name
			}
		}
	}

	resolveApp := func(n scrcpy.DeviceNotification) (name, iconPath string) {
		if n.IsSystem {
			return "系统通知", ""
		}
		pkg := strings.TrimSpace(n.Package)
		pkgKey := strings.ToLower(pkg)
		if entry, ok := appByPkg[pkgKey]; ok {
			name = strings.TrimSpace(entry.Name)
			if name == "" {
				name = catalogNameByPkg[pkgKey]
			}
			if name == "" {
				name = fallbackAppName(pkg, n.ChannelName)
			}
			if p != nil {
				iconPath = scrcpy.ResolveAnyIconPath(p, entry)
			}
			return name, iconPath
		}
		name = catalogNameByPkg[pkgKey]
		if name == "" {
			name = fallbackAppName(pkg, n.ChannelName)
		}
		if p != nil && scrcpy.IsValidPackageName(pkg) {
			iconPath = scrcpy.ResolveAnyIconPath(p, config.AppEntry{Package: pkg})
		}
		return name, iconPath
	}

	newest := regular[0]
	for i := 1; i < len(regular); i++ {
		if regular[i].WhenMs > newest.WhenMs {
			newest = regular[i]
		}
	}

	firstPkg := strings.ToLower(strings.TrimSpace(newest.Package))
	singleApp := true
	for _, n := range regular {
		if strings.ToLower(strings.TrimSpace(n.Package)) != firstPkg {
			singleApp = false
			break
		}
	}

	if singleApp {
		appName, iconPath := resolveApp(newest)
		title := appName
		if rawTitle := strings.TrimSpace(newest.Title); rawTitle != "" && !strings.EqualFold(rawTitle, appName) {
			title = appName + " · " + rawTitle
		}
		body := strings.TrimSpace(newest.Text)
		if body == "" {
			body = strings.TrimSpace(newest.SubText)
		}
		if body == "" {
			body = strings.TrimSpace(newest.Title)
		}
		if body == "" {
			body = "收到新通知，点击查看"
		}
		if len(regular) > 1 {
			body = fmt.Sprintf("(%d 条新消息) %s", len(regular), body)
		}
		targetCopy := newest
		return DesktopToastSpec{
			Title:    truncateRunes(title, 60),
			Body:     truncateRunes(body, 240),
			Silent:   silent,
			Target:   &targetCopy,
			IconPath: iconPath,
		}, true
	}

	seenNames := make(map[string]struct{}, len(regular))
	var names []string
	totalUnique := 0
	for _, n := range regular {
		appName, _ := resolveApp(n)
		key := strings.ToLower(appName)
		if _, ok := seenNames[key]; ok {
			continue
		}
		seenNames[key] = struct{}{}
		totalUnique++
		if len(names) < 3 {
			names = append(names, appName)
		}
	}

	body := strings.Join(names, "、")
	if totalUnique > 3 {
		body += " 等应用有新消息，点击查看"
	} else {
		body += " 有新消息，点击查看"
	}
	return DesktopToastSpec{
		Title:     truncateRunes(fmt.Sprintf("%d 条手机新通知", len(regular)), 60),
		Body:      truncateRunes(body, 240),
		Silent:    silent,
		OpenPanel: true,
	}, true
}
