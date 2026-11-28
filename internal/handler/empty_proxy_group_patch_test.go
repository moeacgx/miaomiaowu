package handler

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPatchEmptyProxyGroups(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		wantGroupNames []string
		wantProxies    map[string][]string // group name -> proxies list
	}{
		{
			name: "single_empty_group",
			input: `proxies:
  - name: node1
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: empty-group
    type: select
  - name: normal-group
    type: select
    proxies:
      - node1
`,
			wantGroupNames: []string{"empty-group"},
			wantProxies: map[string][]string{
				"empty-group":  {"REJECT"},
				"normal-group": {"node1"},
			},
		},
		{
			name: "multiple_empty_groups",
			input: `proxies:
  - name: node1
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: empty1
    type: select
  - name: has-use
    type: select
    use:
      - provider1
  - name: empty2
    type: url-test
`,
			wantGroupNames: []string{"empty1", "empty2"},
			wantProxies: map[string][]string{
				"empty1": {"REJECT"},
				"empty2": {"REJECT"},
			},
		},
		{
			name: "group_with_use",
			input: `proxies: []
proxy-groups:
  - name: has-use
    type: select
    use:
      - provider1
`,
			wantGroupNames: nil,
			wantProxies:    map[string][]string{},
		},
		{
			name: "group_with_filter",
			input: `proxies: []
proxy-groups:
  - name: has-filter
    type: select
    filter: "HK|TW"
`,
			wantGroupNames: nil,
			wantProxies:    map[string][]string{},
		},
		{
			name: "group_with_include_all",
			input: `proxies: []
proxy-groups:
  - name: has-include-all
    type: select
    include-all: true
`,
			wantGroupNames: nil,
			wantProxies:    map[string][]string{},
		},
		{
			name: "group_with_existing_proxies",
			input: `proxies:
  - name: node1
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: has-proxies
    type: select
    proxies:
      - node1
`,
			wantGroupNames: nil,
			wantProxies: map[string][]string{
				"has-proxies": {"node1"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			patched, groupNames, err := patchEmptyProxyGroups([]byte(tt.input))
			if err != nil {
				t.Fatalf("patchEmptyProxyGroups() error = %v", err)
			}

			// 验证返回的组名列表
			if len(groupNames) != len(tt.wantGroupNames) {
				t.Errorf("got %d patched groups, want %d", len(groupNames), len(tt.wantGroupNames))
			}
			for i, name := range groupNames {
				if i >= len(tt.wantGroupNames) {
					break
				}
				if name != tt.wantGroupNames[i] {
					t.Errorf("patched group[%d] = %q, want %q", i, name, tt.wantGroupNames[i])
				}
			}

			// 解析补丁后的 YAML,验证 proxies 字段
			var result map[string]any
			if err := yaml.Unmarshal(patched, &result); err != nil {
				t.Fatalf("failed to parse patched YAML: %v", err)
			}

			groups, ok := result["proxy-groups"].([]any)
			if !ok {
				t.Fatal("proxy-groups not found or not a list")
			}

			for _, g := range groups {
				group, ok := g.(map[string]any)
				if !ok {
					continue
				}
				groupName, ok := group["name"].(string)
				if !ok {
					continue
				}

				wantProxies, hasExpectation := tt.wantProxies[groupName]
				if !hasExpectation {
					continue
				}

				proxies, ok := group["proxies"].([]any)
				if !ok {
					t.Errorf("group %q: proxies field not found or not a list", groupName)
					continue
				}

				if len(proxies) != len(wantProxies) {
					t.Errorf("group %q: got %d proxies, want %d", groupName, len(proxies), len(wantProxies))
					continue
				}

				for i, p := range proxies {
					proxyName, ok := p.(string)
					if !ok {
						t.Errorf("group %q: proxy[%d] is not a string", groupName, i)
						continue
					}
					if i < len(wantProxies) && proxyName != wantProxies[i] {
						t.Errorf("group %q: proxy[%d] = %q, want %q", groupName, i, proxyName, wantProxies[i])
					}
				}
			}
		})
	}
}

func TestPatchEmptyProxyGroups_Integration(t *testing.T) {
	// 模拟真实场景:模板处理器删掉了 use,节点名对不上也被清掉,组就空了
	input := `proxies:
  - name: node1
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: auto-group
    type: url-test
    url: http://www.gstatic.com/generate_204
    interval: 300
  - name: select-group
    type: select
  - name: normal-group
    type: select
    proxies:
      - node1
      - DIRECT
rules:
  - MATCH,PROXY
`

	patched, groupNames, err := patchEmptyProxyGroups([]byte(input))
	if err != nil {
		t.Fatalf("patchEmptyProxyGroups() error = %v", err)
	}

	// 应该补上两个空组
	if len(groupNames) != 2 {
		t.Errorf("got %d patched groups, want 2; groups: %v", len(groupNames), groupNames)
	}

	// 验证补丁后的配置仍可解析且包含预期内容
	var result map[string]any
	if err := yaml.Unmarshal(patched, &result); err != nil {
		t.Fatalf("failed to parse patched YAML: %v", err)
	}

	groups, ok := result["proxy-groups"].([]any)
	if !ok || len(groups) != 3 {
		t.Fatalf("proxy-groups count mismatch")
	}

	// 检查每个被补丁的组都有 proxies: [REJECT]
	for _, name := range groupNames {
		found := false
		for _, g := range groups {
			group := g.(map[string]any)
			if group["name"] == name {
				found = true
				proxies, ok := group["proxies"].([]any)
				if !ok || len(proxies) != 1 || proxies[0] != "REJECT" {
					t.Errorf("group %q: proxies should be [REJECT], got %v", name, proxies)
				}
				break
			}
		}
		if !found {
			t.Errorf("patched group %q not found in result", name)
		}
	}

	// 确保补丁后的 YAML 不破坏其他字段
	if !strings.Contains(string(patched), "MATCH,PROXY") {
		t.Error("rules section should be preserved")
	}
}
