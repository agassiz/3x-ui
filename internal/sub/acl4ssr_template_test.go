package sub

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	yaml "github.com/goccy/go-yaml"

	"github.com/agassiz/3x-ui/v3/internal/web/service"
)

var acl4ssrGroupNames = []string{
	"🔰 节点选择", "♻️ 自动选择", "🤖GPT", "🤖Gemini", "🤖Claude", "🎥 NETFLIX", "⛔️ 广告拦截", "🚫 运营劫持", "🌍 国外媒体",
	"🌏 国内媒体", "Ⓜ️ 微软服务", "📲 电报信息", "🍎 苹果服务", "🎯 全球直连", "🛑 全球拦截", "🐟 漏网之鱼",
}

func readACL4SSRTemplate(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "clash", "acl4ssr-routing.yaml"))
	if err != nil {
		t.Fatalf("read template: %v", err)
	}
	return string(raw)
}

// A misspelled group or rule-provider name makes Clash reject the whole profile,
// so the shipped template must survive the generator and its route-graph check.
func TestACL4SSRRoutingTemplateProducesValidRouteGraph(t *testing.T) {
	seedSubDB(t)
	seedSubInbound(t, "s-acl", "acl", 4431, 1, `{"network":"tcp","security":"none"}`)

	out, _, err := NewSubClashService(true, readACL4SSRTemplate(t), false, NewSubService(service.DefaultRemarkTemplate)).GetClash("s-acl", "req.example.com")
	if err != nil {
		t.Fatalf("GetClash: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(out), &config); err != nil {
		t.Fatalf("generated yaml does not parse: %v\n%s", err, out)
	}
	if err := validateClashRouteGraph(config); err != nil {
		t.Fatalf("route graph invalid: %v", err)
	}

	groups, _ := asAnySlice(config["proxy-groups"])
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, clashProxyGroupName(g))
	}
	if !reflect.DeepEqual(names, acl4ssrGroupNames) {
		t.Fatalf("proxy-groups = %v, want %v", names, acl4ssrGroupNames)
	}
	rules, _ := asAnySlice(config["rules"])
	if len(rules) == 0 || rules[len(rules)-1] != "MATCH,🐟 漏网之鱼" {
		t.Fatalf("last rule = %v, want MATCH,🐟 漏网之鱼", rules[len(rules)-1:])
	}
	if config["port"] != uint64(7890) {
		t.Fatalf("port = %#v, want the template's 7890", config["port"])
	}
}

// Served from a raw URL instead of pasted, the template goes through the remote
// merge, which keeps only groups, providers and rules and re-validates them.
func TestACL4SSRRoutingTemplateMergesAsRemoteSource(t *testing.T) {
	var remote map[string]any
	if err := yaml.Unmarshal([]byte(readACL4SSRTemplate(t)), &remote); err != nil {
		t.Fatalf("template does not parse: %v", err)
	}
	base := map[string]any{
		"proxies":      []any{map[string]any{"name": "node-a", "type": "vless", "server": "203.0.113.5", "port": 443}},
		"proxy-groups": []any{map[string]any{"name": "PROXY", "type": "select", "proxies": []any{"node-a", "DIRECT"}}},
		"rules":        []any{"MATCH,PROXY"},
	}
	if err := mergeRemoteClashRules(base, remote, false); err != nil {
		t.Fatalf("remote merge rejected the template: %v", err)
	}
	if _, exists := base["dns"]; exists {
		t.Fatal("base unexpectedly received dns when allowClientConfig is false")
	}
	if _, exists := base["sniffer"]; exists {
		t.Fatal("base unexpectedly received sniffer when allowClientConfig is false")
	}

	baseWithDNS := map[string]any{
		"proxies":      []any{map[string]any{"name": "node-a", "type": "vless", "server": "203.0.113.5", "port": 443}},
		"proxy-groups": []any{map[string]any{"name": "PROXY", "type": "select", "proxies": []any{"node-a", "DIRECT"}}},
		"rules":        []any{"MATCH,PROXY"},
	}
	if err := mergeRemoteClashRules(baseWithDNS, remote, true); err != nil {
		t.Fatalf("remote merge with client config rejected the template: %v", err)
	}
	dnsCfg, ok := baseWithDNS["dns"].(map[string]any)
	if !ok {
		t.Fatalf("merged dns = %T, want map[string]any", baseWithDNS["dns"])
	}
	nameservers, ok := asAnySlice(dnsCfg["nameserver"])
	if !ok {
		t.Fatalf("merged dns nameserver = %T, want slice", dnsCfg["nameserver"])
	}
	wantNameservers := []any{
		"https://1.1.1.1/dns-query#🔰 节点选择",
		"https://8.8.8.8/dns-query#🔰 节点选择",
	}
	if !reflect.DeepEqual(nameservers, wantNameservers) {
		t.Fatalf("merged dns nameserver = %v, want %v", nameservers, wantNameservers)
	}
	policy, ok := dnsCfg["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatalf("merged dns nameserver-policy = %T, want map[string]any", dnsCfg["nameserver-policy"])
	}
	cnPolicy, ok := asAnySlice(policy["rule-set:ChinaDomain,Private"])
	if !ok {
		t.Fatalf("merged dns nameserver-policy[rule-set:ChinaDomain,Private] = %T, want slice", policy["rule-set:ChinaDomain,Private"])
	}
	wantCNPolicy := []any{
		"https://doh.pub/dns-query#DIRECT",
		"https://dns.alidns.com/dns-query#DIRECT",
	}
	if !reflect.DeepEqual(cnPolicy, wantCNPolicy) {
		t.Fatalf("merged dns nameserver-policy[rule-set:ChinaDomain,Private] = %v, want %v", cnPolicy, wantCNPolicy)
	}
	if dnsCfg["fake-ip-filter-mode"] != "rule" {
		t.Fatalf("merged dns fake-ip-filter-mode = %#v, want rule", dnsCfg["fake-ip-filter-mode"])
	}
	if _, exists := policy["rule-set:AppleCN"]; !exists {
		t.Fatal("merged dns nameserver-policy missing rule-set:AppleCN")
	}
	if _, exists := policy["rule-set:OpenAi,AI"]; !exists {
		t.Fatal("merged dns nameserver-policy missing rule-set:OpenAi,AI")
	}
	if _, exists := policy["rule-set:Gemini"]; !exists {
		t.Fatal("merged dns nameserver-policy missing rule-set:Gemini")
	}
	if _, exists := policy["rule-set:Claude"]; !exists {
		t.Fatal("merged dns nameserver-policy missing rule-set:Claude")
	}
	if _, ok := baseWithDNS["sniffer"].(map[string]any); !ok {
		t.Fatalf("merged sniffer = %T, want map[string]any", baseWithDNS["sniffer"])
	}
}

func TestShadowrocketACL4SSRConfMatchesShippedTemplate(t *testing.T) {
	shipped, err := os.ReadFile(filepath.Join("..", "..", "deploy", "shadowrocket", "acl4ssr.conf"))
	if err != nil {
		t.Fatalf("read shipped shadowrocket template: %v", err)
	}
	if !bytes.Equal(shipped, shadowrocketACL4SSRConf) {
		t.Fatal("embedded shadowrocket_acl4ssr.conf differs from deploy/shadowrocket/acl4ssr.conf")
	}

	conf := string(shipped)
	for _, want := range []string{
		"[General]",
		"dns-server = https://1.1.1.1/dns-query#proxy=PROXY,https://8.8.8.8/dns-query#proxy=PROXY",
		"direct-dns-server = https://doh.pub/dns-query",
		"block-quic = all-proxy",
		"ipv6 = false",
		"[Proxy Group]",
		"[Rule]",
		"DOMAIN,clientservices.googleapis.com,🤖Gemini",
		"DOMAIN-SUFFIX,claude.ai,🤖Claude",
		"GEOIP,CN,🎯 全球直连",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("shadowrocket conf missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"GoogleCN.list",
		"GoogleFCM.list",
	} {
		if strings.Contains(conf, unwanted) {
			t.Fatalf("shadowrocket conf must not contain %q", unwanted)
		}
	}

	groupPos := 0
	for _, group := range acl4ssrGroupNames {
		prefix := group + " = "
		idx := strings.Index(conf[groupPos:], prefix)
		if idx < 0 {
			t.Fatalf("shadowrocket conf missing group %q in order after offset %d", group, groupPos)
		}
		groupPos += idx + len(prefix)
	}
	for line := range strings.SplitSeq(conf, "\n") {
		if strings.HasPrefix(line, "🤖GPT = ") && strings.Contains(line, "♻️ 自动选择") {
			t.Fatalf("🤖GPT group must not auto-switch: %s", line)
		}
		if strings.HasPrefix(line, "🤖Gemini = ") && strings.Contains(line, "♻️ 自动选择") {
			t.Fatalf("🤖Gemini group must not auto-switch: %s", line)
		}
		if strings.HasPrefix(line, "🤖Claude = ") && strings.Contains(line, "♻️ 自动选择") {
			t.Fatalf("🤖Claude group must not auto-switch: %s", line)
		}
	}

	clashRaw := readACL4SSRTemplate(t)
	var clashCfg map[string]any
	if err := yaml.Unmarshal([]byte(clashRaw), &clashCfg); err != nil {
		t.Fatalf("unmarshal clash template: %v", err)
	}
	providers, _ := clashCfg["rule-providers"].(map[string]any)
	if len(providers) != 25 {
		t.Fatalf("expected 25 rule-providers in clash template, got %d", len(providers))
	}
	for name, entry := range providers {
		providerMap, _ := entry.(map[string]any)
		// Shadowrocket does not support Mihomo .mrs binary rule-sets; it continues to use ACL4SSR .list URLs.
		if format, _ := providerMap["format"].(string); format != "text" {
			continue
		}
		urlStr, _ := providerMap["url"].(string)
		if !strings.Contains(conf, "RULE-SET,"+urlStr+",") {
			t.Fatalf("shadowrocket conf missing RULE-SET for %s (%s)", name, urlStr)
		}
	}
	trimmed := strings.TrimSpace(conf)
	if !strings.HasSuffix(trimmed, "FINAL,🐟 漏网之鱼") {
		t.Fatalf("shadowrocket conf must end with FINAL,🐟 漏网之鱼")
	}
}
