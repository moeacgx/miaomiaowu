package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const templateFixture = `proxies:
  - name: __PROXY_NODES__
proxy-groups:
  - name: 🚀 节点选择
    type: select
    proxies:
      - __PROXY_NODES__
      - 香港节点
      - 🇭🇰 HK-01
      - 🇭🇰 HK-02
      - DIRECT
  - name: 香港节点
    type: select
    use:
      - provider1
    proxies:
      - 🇭🇰 HK-01
  - name: 美国节点
    type: select
    filter: "(?i)us|美国"
    proxies:
      - 🇺🇸 US-01
      - __REGION_PROXY_GROUPS__
  - name: 自动选择
    type: url-test
    proxies:
      - 🇭🇰 HK-01
      - 🇭🇰 HK-02
rules:
  - MATCH,🚀 节点选择
`

func readTemplateProxies(t *testing.T, path, groupName string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		ProxyGroups []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, g := range cfg.ProxyGroups {
		if g["name"] == groupName {
			proxies, ok := g["proxies"].([]any)
			if !ok {
				return nil
			}
			result := make([]string, len(proxies))
			for i, p := range proxies {
				result[i], _ = p.(string)
			}
			return result
		}
	}
	t.Fatalf("group %q not found", groupName)
	return nil
}

func TestSyncNodeNameInTemplates_Rename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	if err := syncNodeNameInTemplates(dir, "🇭🇰 HK-01", "🇭🇰 香港-01"); err != nil {
		t.Fatal(err)
	}

	// Should update exact matches in proxies arrays
	want := []string{"__PROXY_NODES__", "香港节点", "🇭🇰 香港-01", "🇭🇰 HK-02", "DIRECT"}
	got := readTemplateProxies(t, path, "🚀 节点选择")
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("🚀 节点选择 proxies = %v, want %v", got, want)
	}

	// Check 香港节点 group
	want2 := []string{"🇭🇰 香港-01"}
	got2 := readTemplateProxies(t, path, "香港节点")
	if strings.Join(got2, ",") != strings.Join(want2, ",") {
		t.Errorf("香港节点 proxies = %v, want %v", got2, want2)
	}

	// Check 自动选择 group - should update both occurrences
	want3 := []string{"🇭🇰 香港-01", "🇭🇰 HK-02"}
	got3 := readTemplateProxies(t, path, "自动选择")
	if strings.Join(got3, ",") != strings.Join(want3, ",") {
		t.Errorf("自动选择 proxies = %v, want %v", got3, want3)
	}
}

func TestSyncNodeNameInTemplates_DoesNotModifyMarkers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	// Try to rename a marker - should not change
	if err := syncNodeNameInTemplates(dir, "__PROXY_NODES__", "NewName"); err != nil {
		t.Fatal(err)
	}

	// Markers should remain unchanged
	got := readTemplateProxies(t, path, "🚀 节点选择")
	if got[0] != "__PROXY_NODES__" {
		t.Errorf("marker was modified: got %q", got[0])
	}
}

func TestSyncNodeNameInTemplates_DoesNotModifySpecialOutbound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	// Try to rename DIRECT - should not change
	if err := syncNodeNameInTemplates(dir, "DIRECT", "DIRECT2"); err != nil {
		t.Fatal(err)
	}

	got := readTemplateProxies(t, path, "🚀 节点选择")
	has := false
	for _, p := range got {
		if p == "DIRECT" {
			has = true
		}
	}
	if !has {
		t.Errorf("DIRECT should remain, got %v", got)
	}
}

func TestDeleteNodeFromTemplates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	if err := deleteNodeFromTemplates(dir, "🇭🇰 HK-01"); err != nil {
		t.Fatal(err)
	}

	// Should remove exact matches
	want := []string{"__PROXY_NODES__", "香港节点", "🇭🇰 HK-02", "DIRECT"}
	got := readTemplateProxies(t, path, "🚀 节点选择")
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("🚀 节点选择 proxies = %v, want %v", got, want)
	}

	// Check 香港节点 - should be empty after deletion
	got2 := readTemplateProxies(t, path, "香港节点")
	if len(got2) != 0 {
		t.Errorf("香港节点 proxies should be empty, got %v", got2)
	}

	// Check 自动选择 - should only have HK-02
	want3 := []string{"🇭🇰 HK-02"}
	got3 := readTemplateProxies(t, path, "自动选择")
	if strings.Join(got3, ",") != strings.Join(want3, ",") {
		t.Errorf("自动选择 proxies = %v, want %v", got3, want3)
	}
}

func TestDeleteNodeFromTemplates_DoesNotDeleteGroups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	// Try to delete a group name that also appears in proxies - should only remove from proxies, not delete the group itself
	if err := deleteNodeFromTemplates(dir, "香港节点"); err != nil {
		t.Fatal(err)
	}

	// The group name in 🚀 节点选择 should be removed
	got := readTemplateProxies(t, path, "🚀 节点选择")
	for _, p := range got {
		if p == "香港节点" {
			t.Errorf("香港节点 should be removed from proxies list")
		}
	}

	// But the 香港节点 group itself should still exist
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		ProxyGroups []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range cfg.ProxyGroups {
		if g["name"] == "香港节点" {
			found = true
		}
	}
	if !found {
		t.Errorf("香港节点 group should still exist")
	}
}

func TestDeleteNodeFromTemplates_DoesNotDeleteMarkers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	if err := os.WriteFile(path, []byte(templateFixture), 0644); err != nil {
		t.Fatal(err)
	}

	// Try to delete markers - should not affect them
	if err := deleteNodeFromTemplates(dir, "__PROXY_NODES__"); err != nil {
		t.Fatal(err)
	}
	if err := deleteNodeFromTemplates(dir, "__REGION_PROXY_GROUPS__"); err != nil {
		t.Fatal(err)
	}

	got := readTemplateProxies(t, path, "🚀 节点选择")
	if got[0] != "__PROXY_NODES__" {
		t.Errorf("__PROXY_NODES__ marker should remain")
	}

	got2 := readTemplateProxies(t, path, "美国节点")
	found := false
	for _, p := range got2 {
		if p == "__REGION_PROXY_GROUPS__" {
			found = true
		}
	}
	if !found {
		t.Errorf("__REGION_PROXY_GROUPS__ marker should remain")
	}
}
