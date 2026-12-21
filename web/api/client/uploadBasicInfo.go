package client

import (
	"encoding/json"
	"net"
	"unicode/utf8"

	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/internal/config"
	"github.com/komari-monitor/komari/utils/geoip"
)

func getClientIPType(ip net.IP) int {
	// 0:ipv4 1:ipv6 -1:错误的输入
	if ip == nil {
		return -1
	}
	if ip.To4() == nil {
		return 1
	}
	return 0
}

var agentBasicInfoKeys = map[string]bool{
	"cpu_name": true, "cpu_cores": true, "cpu_physical_cores": true, "arch": true, "os": true,
	"kernel_version": true, "ipv4": true, "ipv6": true, "mem_total": true, "swap_total": true,
	"disk_total": true, "gpu_name": true, "virtualization": true, "version": true,
}

const maxBasicInfoValueBytes = 512

func truncateBasicInfo(s string) string {
	if len(s) <= maxBasicInfoValueBytes {
		return s
	}
	s = s[:maxBasicInfoValueBytes]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func saveClientBasicInfo(info map[string]interface{}, uuid string, fallbackIP string) error {
	// Agents describe their hardware and system only. Name, token, visibility,
	// billing, tags and every other column are managed by the administrator, and
	// contact time is observed by the server.
	for key, value := range info {
		if !agentBasicInfoKeys[key] {
			delete(info, key)
			continue
		}
		// Values are shown to every visitor: keep scalars only, and bound text.
		switch v := value.(type) {
		case string:
			info[key] = truncateBasicInfo(v)
		case float64, bool, nil, int, int64, uint64, json.Number:
		default:
			delete(info, key)
		}
	}
	info["uuid"] = uuid
	applyFallbackClientIP(info, fallbackIP)
	appendClientRegionFromGeoIP(info)
	return clients.SaveClientInfo(info)
}

func applyFallbackClientIP(info map[string]interface{}, fallbackIP string) {
	if hasClientIP(info) {
		return
	}
	ip := net.ParseIP(fallbackIP)

	switch getClientIPType(ip) {
	case 0:
		info["ipv4"] = fallbackIP
	case 1:
		info["ipv6"] = fallbackIP
	}
}

func hasClientIP(info map[string]interface{}) bool {
	if ipv4, ok := info["ipv4"].(string); ok && ipv4 != "" {
		return true
	}
	if ipv6, ok := info["ipv6"].(string); ok && ipv6 != "" {
		return true
	}
	return false
}

func appendClientRegionFromGeoIP(info map[string]interface{}) {
	cfg, err := config.GetAs[bool](config.GeoIpEnabledKey)
	if err != nil || !cfg {
		return
	}

	for _, key := range []string{"ipv4", "ipv6"} {
		ipStr, ok := info[key].(string)
		if !ok || ipStr == "" {
			continue
		}
		ip := net.ParseIP(ipStr)
		if ip == nil {
			continue
		}
		record, _ := geoip.GetGeoInfo(ip)
		if record == nil {
			continue
		}
		region := geoip.GetRegionUnicodeEmoji(record.ISOCode)
		if region == "" {
			continue
		}
		info["region"] = region
		return
	}
}
