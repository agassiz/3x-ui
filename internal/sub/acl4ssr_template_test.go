package sub

import (
	"os"
	"path/filepath"
	"reflect"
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
	cnPolicy, ok := asAnySlice(policy["geosite:cn,private"])
	if !ok {
		t.Fatalf("merged dns nameserver-policy[geosite:cn,private] = %T, want slice", policy["geosite:cn,private"])
	}
	wantCNPolicy := []any{
		"https://doh.pub/dns-query#DIRECT",
		"https://dns.alidns.com/dns-query#DIRECT",
	}
	if !reflect.DeepEqual(cnPolicy, wantCNPolicy) {
		t.Fatalf("merged dns nameserver-policy[geosite:cn,private] = %v, want %v", cnPolicy, wantCNPolicy)
	}
	if _, exists := policy["geosite:anthropic"]; !exists {
		t.Fatal("merged dns nameserver-policy missing geosite:anthropic")
	}
	if _, ok := baseWithDNS["sniffer"].(map[string]any); !ok {
		t.Fatalf("merged sniffer = %T, want map[string]any", baseWithDNS["sniffer"])
	}
}
