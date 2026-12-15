package scrcpy

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xjax/scrcpy-gui/internal/paths"
)

// AppCatalogCache stores the last discovered device app list inside data/cache/catalog.json.
type AppCatalogCache struct {
	DeviceKey string          `json:"deviceKey,omitempty"`
	UpdatedAt int64           `json:"updatedAt,omitempty"`
	Apps      []DeviceAppItem `json:"apps"`
}

// DeviceCatalogKey builds a stable identifier for a connected phone across dynamic wireless ports.
func DeviceCatalogKey(d ConnectedDevice) string {
	model := strings.TrimSpace(d.Model)
	serial := strings.TrimSpace(d.Serial)
	if isMDNSSerial(serial) {
		return model + "|mdns:" + strings.ToLower(extractMDNSDeviceID(serial))
	}
	if d.IsWireless {
		if host, _, err := net.SplitHostPort(serial); err == nil {
			host = strings.TrimSpace(host)
			if host != "" {
				return model + "|ip:" + strings.ToLower(host)
			}
		}
	}
	return model + "|" + serial
}

// LoadAppCatalogCache reads cached device applications from data/cache/catalog.json.
func LoadAppCatalogCache(p *paths.Paths) AppCatalogCache {
	if p == nil {
		return AppCatalogCache{}
	}
	raw, err := os.ReadFile(p.AppCatalogCachePath())
	if err != nil {
		return AppCatalogCache{}
	}
	var cache AppCatalogCache
	if err := json.Unmarshal(raw, &cache); err != nil {
		return AppCatalogCache{}
	}
	return cache
}

// SaveAppCatalogCache atomically persists the device application catalog to data/cache/catalog.json.
func SaveAppCatalogCache(p *paths.Paths, cache AppCatalogCache) error {
	if p == nil {
		return nil
	}
	if cache.Apps == nil {
		cache.Apps = []DeviceAppItem{}
	}
	cacheDir := p.CacheDir()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	tmpFile, err := os.CreateTemp(cacheDir, "catalog-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	destPath := p.AppCatalogCachePath()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(destPath)
		if err2 := os.Rename(tmpPath, destPath); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}
