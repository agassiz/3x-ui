package sub

import (
	"regexp"
	"strings"
)

const DefaultShadowrocketRealityFingerprint = "safari26_3"

var shadowrocketUserAgentRegex = regexp.MustCompile(`(?i)\bshadowrocket`)

// IsShadowrocketClient checks if the client user-agent identifies as Shadowrocket.
func IsShadowrocketClient(userAgent string) bool {
	return shadowrocketUserAgentRegex.MatchString(userAgent)
}

func shadowrocketRealityFingerprint(fp string) string {
	trimmed := strings.TrimSpace(fp)
	if trimmed == "" || strings.EqualFold(trimmed, "chrome") {
		return DefaultShadowrocketRealityFingerprint
	}
	return trimmed
}
