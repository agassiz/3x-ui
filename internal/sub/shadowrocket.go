package sub

import (
	_ "embed"
	"regexp"
	"strings"
)

const DefaultShadowrocketRealityFingerprint = "safari26_3"

//go:embed shadowrocket_acl4ssr.conf
var shadowrocketACL4SSRConf []byte

var shadowrocketUserAgentRegex = regexp.MustCompile(`(?i)\bshadowrocket`)

// IsShadowrocketClient checks if the client user-agent identifies as Shadowrocket.
func IsShadowrocketClient(userAgent string) bool {
	return shadowrocketUserAgentRegex.MatchString(userAgent)
}

func isShadowrocketConfFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "shadowrocket", "shadowrocket-conf":
		return true
	default:
		return false
	}
}

func renderShadowrocketConf(selfURL string) []byte {
	trimmedURL := strings.TrimSpace(selfURL)
	if trimmedURL == "" {
		return shadowrocketACL4SSRConf
	}
	header := "#!MANAGED-CONFIG " + trimmedURL + " interval=86400 strict=false\n"
	body := strings.Replace(string(shadowrocketACL4SSRConf), "[General]\n", "[General]\nupdate-url = "+trimmedURL+"\n", 1)
	return []byte(header + body)
}

func shadowrocketRealityFingerprint(fp string) string {
	trimmed := strings.TrimSpace(fp)
	if trimmed == "" || strings.EqualFold(trimmed, "chrome") {
		return DefaultShadowrocketRealityFingerprint
	}
	return trimmed
}
