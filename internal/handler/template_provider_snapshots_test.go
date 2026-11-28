package handler

import (
	"strings"
	"testing"

	"miaomiaowu/internal/storage"
)

func TestPrepareTemplateWithoutSnapshotsIsUntouched(t *testing.T) {
	content := "proxy-groups:\n  - name: 节点选择\n    type: select\n    include-all-providers: true\n"
	providers := map[string][]string{"旧集合": {"节点A"}}
	got, plan := prepareTemplateProviderSnapshots(t.Context(), nil, "", content, nil, providers)
	if got != content {
		t.Fatalf("old template content changed:\n%s", got)
	}
	if plan != nil {
		t.Fatal("old template should not produce a provider plan")
	}
	if len(providers) != 1 || providers["旧集合"][0] != "节点A" {
		t.Fatalf("providers map changed: %#v", providers)
	}
}

func TestApplyMMWSnapshotResolvesOnlyMatchingSubscription(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: 良心云-HK香港节点
    subscription_id: 7
    filter: HK|香港
    process_mode: mmw
proxy-groups:
  - name: 节点选择
    type: select
    use:
      - 良心云-HK香港节点
    proxies:
      - 🚀 自动选择
      - 良心云-HK香港节点
`
	nodes := []storage.Node{
		{NodeName: "HK-1", Enabled: true, Tag: "良心云", Tags: []string{"良心云"}},
		{NodeName: "US-1", Enabled: true, Tag: "良心云", Tags: []string{"良心云"}},
		{NodeName: "HK-其他", Enabled: true, Tag: "别的订阅", Tags: []string{"别的订阅"}},
		{NodeName: "停用", Enabled: false, Tag: "良心云", Tags: []string{"良心云"}},
	}
	subs := map[int64]storage.ExternalSubscription{7: {ID: 7, Name: "良心云"}}
	providers := map[string][]string{"未选集合": {"别的节点"}}
	got, plan := applyProxyProviderSnapshots(content, nodes, subs, providers, []proxyProviderSnapshot{{
		Name: "良心云-HK香港节点", SubscriptionID: 7, Filter: "HK|香港", ProcessMode: "mmw",
	}})
	if plan != nil {
		t.Fatalf("mmw snapshot should not produce a client plan, plan=%#v", plan.clientUses)
	}
	if _, ok := providers["未选集合"]; !ok {
		t.Fatal("unselected provider was removed")
	}
	gotNames := providers["良心云-HK香港节点"]
	if len(gotNames) != 1 || gotNames[0] != "HK-1" {
		t.Fatalf("resolved nodes = %#v", gotNames)
	}
	if strings.Contains(got, "proxy-provider-snapshots:") {
		t.Fatalf("snapshot key leaked into processor input:\n%s", got)
	}
	// mmw 模式：快照名应该从 proxies 里移除，节点名应该在 proxies 里
	if strings.Contains(got, "- 良心云-HK香港节点\n") {
		t.Fatalf("snapshot name still listed as a proxy member:\n%s", got)
	}
	if !strings.Contains(got, "- HK-1\n") {
		t.Fatalf("resolved node HK-1 not in proxies:\n%s", got)
	}
	// mmw 模式：use 中不应该有这个快照（如果 use 字段还在的话）
	if strings.Contains(got, "use:") {
		useSection := got[strings.Index(got, "use:"):]
		if strings.Contains(useSection, "良心云-HK香港节点") {
			t.Fatalf("mmw snapshot should not be in use:\n%s", got)
		}
	}
}

func TestApplyClientSnapshotRestoresUseWithoutOtherProviders(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: 良心云-HK香港节点
    subscription_id: 7
    filter: HK
    process_mode: client
  - name: 未选集合
    subscription_id: 8
    process_mode: client
proxy-groups:
  - name: 节点选择
    type: select
    use:
      - 良心云-HK香港节点
`
	snapshots := []proxyProviderSnapshot{
		{Name: "良心云-HK香港节点", SubscriptionID: 7, Filter: "HK", ProcessMode: "client"},
		{Name: "未选集合", SubscriptionID: 8, ProcessMode: "client"},
	}
	prepared, plan := applyProxyProviderSnapshots(content, nil, nil, map[string][]string{}, snapshots)
	if plan == nil || len(plan.clientUses["节点选择"]) != 1 || plan.clientUses["节点选择"][0] != "良心云-HK香港节点" {
		t.Fatalf("client use plan = %#v", plan)
	}
	if strings.Contains(prepared, "未选集合") {
		t.Fatalf("unselected snapshot leaked:\n%s", prepared)
	}
	configs := []storage.ProxyProviderConfig{
		{ID: 3, Name: "良心云-HK香港节点", Type: "http", Interval: 3600, ProcessMode: "client"},
		{ID: 4, Name: "未选集合", Type: "http", Interval: 3600, ProcessMode: "client"},
	}
	// 处理器会删掉占位符以外的 use。这里直接把准备后的结果交给收尾，确认只写回选中的集合。
	finished := finishTemplateProviderSnapshots(prepared, plan, configs)
	if !strings.Contains(finished, "use:") || !strings.Contains(finished, "良心云-HK香港节点") {
		t.Fatalf("selected provider missing from use:\n%s", finished)
	}
	if strings.Contains(finished, "未选集合") {
		t.Fatalf("unselected provider was added:\n%s", finished)
	}
	if !strings.Contains(finished, "/api/proxy-provider/3") {
		t.Fatalf("client proxy-provider url missing:\n%s", finished)
	}
	if strings.Contains(finished, clientProviderUsePlaceholder) {
		t.Fatalf("placeholder left in output:\n%s", finished)
	}
}

func TestIncludeAllProvidersKeepsClientUseInProcessorInput(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: 选中集合
    subscription_id: 1
    process_mode: client
proxy-groups:
  - name: 节点选择
    type: select
    include-all-providers: true
    use:
      - 选中集合
`
	prepared, plan := applyProxyProviderSnapshots(content, nil, nil, map[string][]string{}, []proxyProviderSnapshot{{
		Name: "选中集合", SubscriptionID: 1, ProcessMode: "client",
	}})
	if plan != nil {
		t.Fatal("include-all-providers should keep the old expansion path")
	}
	if !strings.Contains(prepared, "include-all-providers: true") || !strings.Contains(prepared, "选中集合") {
		t.Fatalf("old switch input changed:\n%s", prepared)
	}
}

func TestMMWSnapshotOnlyInUseExpandsToProxies(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: 千速喵-🇺🇸美国节点
    subscription_id: 10
    filter: 🇺🇸|美国|US
    process_mode: mmw
proxy-groups:
  - name: 千速喵-🇺🇸美国节点
    type: fallback
    use:
      - 千速喵-🇺🇸美国节点
    hidden: true
`
	nodes := []storage.Node{
		{NodeName: "🇺🇸 US-Node1", Enabled: true, Tag: "千速喵", Tags: []string{"千速喵"}},
		{NodeName: "🇺🇸 US-Node2", Enabled: true, Tag: "千速喵", Tags: []string{"千速喵"}},
		{NodeName: "🇯🇵 JP-Node", Enabled: true, Tag: "千速喵", Tags: []string{"千速喵"}},
	}
	subs := map[int64]storage.ExternalSubscription{10: {ID: 10, Name: "千速喵"}}
	providers := map[string][]string{}
	got, _ := applyProxyProviderSnapshots(content, nodes, subs, providers, []proxyProviderSnapshot{{
		Name: "千速喵-🇺🇸美国节点", SubscriptionID: 10, Filter: "🇺🇸|美国|US", ProcessMode: "mmw",
	}})

	// 组上不应该有 use 字段
	if strings.Contains(got, "use:") {
		t.Fatalf("mmw-only group should not have use field:\n%s", got)
	}
	// 应该有 proxies 字段，包含匹配的节点
	if !strings.Contains(got, "proxies:") {
		t.Fatalf("missing proxies field:\n%s", got)
	}
	if !strings.Contains(got, "US-Node1") || !strings.Contains(got, "US-Node2") {
		t.Fatalf("filtered US nodes not in proxies:\n%s", got)
	}
	if strings.Contains(got, "JP-Node") {
		t.Fatalf("non-matching JP node should not be in proxies:\n%s", got)
	}
	// providers 映射应该有解析结果
	if len(providers["千速喵-🇺🇸美国节点"]) != 2 {
		t.Fatalf("providers map should have 2 nodes, got %#v", providers["千速喵-🇺🇸美国节点"])
	}
}

func TestMMWSnapshotNoMatchGetsREJECT(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: 千速喵-🇺🇸美国节点
    subscription_id: 10
    filter: 🇺🇸|美国|US
    process_mode: mmw
proxy-groups:
  - name: 千速喵-🇺🇸美国节点
    type: fallback
    use:
      - 千速喵-🇺🇸美国节点
`
	nodes := []storage.Node{
		{NodeName: "🇯🇵 JP-Node", Enabled: true, Tag: "千速喵", Tags: []string{"千速喵"}},
		{NodeName: "🇭🇰 HK-Node", Enabled: true, Tag: "千速喵", Tags: []string{"千速喵"}},
	}
	subs := map[int64]storage.ExternalSubscription{10: {ID: 10, Name: "千速喵"}}
	providers := map[string][]string{}
	got, _ := applyProxyProviderSnapshots(content, nodes, subs, providers, []proxyProviderSnapshot{{
		Name: "千速喵-🇺🇸美国节点", SubscriptionID: 10, Filter: "🇺🇸|美国|US", ProcessMode: "mmw",
	}})

	// 组应该存在，包含 REJECT
	if !strings.Contains(got, "proxy-groups:") {
		t.Fatalf("proxy-groups section missing:\n%s", got)
	}
	if !strings.Contains(got, "千速喵") && !strings.Contains(got, "美国节点") {
		t.Fatalf("group name missing:\n%s", got)
	}
	if !strings.Contains(got, "REJECT") {
		t.Fatalf("group should contain REJECT when no nodes match:\n%s", got)
	}
	// 不应该包含不匹配的节点
	if strings.Contains(got, "JP-Node") || strings.Contains(got, "HK-Node") {
		t.Fatalf("non-matching nodes should not be in group:\n%s", got)
	}
	// providers 映射应该只有 REJECT
	if len(providers["千速喵-🇺🇸美国节点"]) != 1 || providers["千速喵-🇺🇸美国节点"][0] != "REJECT" {
		t.Fatalf("providers map should have [REJECT], got %#v", providers["千速喵-🇺🇸美国节点"])
	}
}

func TestMMWAndClientSnapshotsMixed(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: mmw快照
    subscription_id: 1
    filter: US
    process_mode: mmw
  - name: client快照
    subscription_id: 2
    process_mode: client
proxy-groups:
  - name: 混合组
    type: select
    use:
      - mmw快照
      - client快照
    proxies:
      - 其他组
`
	nodes := []storage.Node{
		{NodeName: "US-1", Enabled: true, Tag: "订阅1", Tags: []string{"订阅1"}},
	}
	subs := map[int64]storage.ExternalSubscription{
		1: {ID: 1, Name: "订阅1"},
		2: {ID: 2, Name: "订阅2"},
	}
	providers := map[string][]string{}
	got, plan := applyProxyProviderSnapshots(content, nodes, subs, providers, []proxyProviderSnapshot{
		{Name: "mmw快照", SubscriptionID: 1, Filter: "US", ProcessMode: "mmw"},
		{Name: "client快照", SubscriptionID: 2, ProcessMode: "client"},
	})

	// client快照应该在 plan 里
	if plan == nil || len(plan.clientUses["混合组"]) != 1 || plan.clientUses["混合组"][0] != "client快照" {
		t.Fatalf("client plan missing or wrong: %#v", plan)
	}
	// mmw快照应该展开到 proxies
	if !strings.Contains(got, "US-1") {
		t.Fatalf("mmw resolved node not in proxies:\n%s", got)
	}
	// use 里不应该有 mmw快照
	useIdx := strings.Index(got, "use:")
	if useIdx != -1 {
		useSection := got[useIdx:]
		if strings.Contains(useSection, "mmw快照") {
			t.Fatalf("mmw snapshot should not be in use:\n%s", got)
		}
	}
	// 其他组引用应该保留
	if !strings.Contains(got, "其他组") {
		t.Fatalf("non-snapshot proxy reference removed:\n%s", got)
	}
}

func TestGroupReferenceNotExpandedByMMW(t *testing.T) {
	content := `proxy-provider-snapshots:
  - name: mmw快照
    subscription_id: 1
    process_mode: mmw
proxy-groups:
  - name: 上层组
    type: select
    proxies:
      - mmw快照
      - 其他组
`
	nodes := []storage.Node{
		{NodeName: "节点1", Enabled: true, Tag: "订阅1", Tags: []string{"订阅1"}},
	}
	subs := map[int64]storage.ExternalSubscription{1: {ID: 1, Name: "订阅1"}}
	providers := map[string][]string{}
	got, _ := applyProxyProviderSnapshots(content, nodes, subs, providers, []proxyProviderSnapshot{
		{Name: "mmw快照", SubscriptionID: 1, ProcessMode: "mmw"},
	})

	// proxies 里的快照名（组引用）应该保留，不应该被展开
	proxiesSection := got[strings.Index(got, "proxies:"):]
	if !strings.Contains(proxiesSection, "mmw快照") {
		t.Fatalf("snapshot name in proxies should be kept (it was a group reference):\n%s", got)
	}
	// 不应该展开成节点
	if strings.Contains(got, "节点1") {
		t.Fatalf("group reference should not be expanded:\n%s", got)
	}
	// 其他组引用应该保留
	if !strings.Contains(got, "其他组") {
		t.Fatalf("non-snapshot group reference removed:\n%s", got)
	}
}

