package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const externalSubYAML = `proxies:
  - name: 🇭🇰 香港-01
    type: ss
    server: 1.1.1.1
    port: 443
    cipher: aes-128-gcm
    {{PASSWORD_abc123}}: pass1
  - name: 🇸🇬 新加坡-01
    type: ss
    server: 2.2.2.2
    port: 443
    cipher: aes-128-gcm
    {{PASSWORD_abc123}}: pass2
`

const externalTemplateYAML = `proxies:
  - name: __PROXY_NODES__
proxy-groups:
  - name: 🚀 节点选择
    type: select
    proxies:
      - __PROXY_NODES__
      - 🇭🇰 香港-01
      - 🇸🇬 新加坡-01
      - DIRECT
  - name: 自动选择
    type: url-test
    use:
      - external-sub
    proxies:
      - 🇭🇰 香港-01
      - 🇸🇬 新加坡-01
rules:
  - MATCH,🚀 节点选择
`

// TestExternalSyncRenameUpdatesTemplates 测试外部订阅改名时同步更新规则模板
func TestExternalSyncRenameUpdatesTemplates(t *testing.T) {
	// Setup directories
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create subscription file
	subPath := filepath.Join(subscribeDir, "external.yaml")
	if err := os.WriteFile(subPath, []byte(externalSubYAML), 0644); err != nil {
		t.Fatal(err)
	}

	// Create template file
	templatePath := filepath.Join(templatesDir, "test.yaml")
	if err := os.WriteFile(templatePath, []byte(externalTemplateYAML), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a temporary manager for this test
	oldManager := globalTemplateSyncManager
	globalTemplateSyncManager = &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}
	defer func() { globalTemplateSyncManager = oldManager }()

	// Simulate external sync rename: 🇭🇰 香港-01 -> 🇭🇰 HK-Premium
	updates := []NodeUpdate{
		{
			OldName:         "🇭🇰 香港-01",
			NewName:         "🇭🇰 HK-Premium",
			ClashConfigJSON: `{"name":"🇭🇰 HK-Premium","type":"ss","server":"1.1.1.1","port":443,"cipher":"aes-128-gcm","{{PASSWORD_abc123}}":"pass1"}`,
		},
	}

	// Call the functions that external sync would call
	if err := batchSyncNodesToYAMLFiles(subscribeDir, updates); err != nil {
		t.Fatal(err)
	}
	// This is what we're testing - external sync now calls this
	if err := globalTemplateSyncManager.BatchSyncNodeNamesInTemplatesWithLock(updates); err != nil {
		t.Fatal(err)
	}

	// Verify template was updated
	got := readTemplateProxies(t, templatePath, "🚀 节点选择")
	want := []string{"__PROXY_NODES__", "🇭🇰 HK-Premium", "🇸🇬 新加坡-01", "DIRECT"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("template proxies = %v, want %v", got, want)
	}

	// Verify 'use' and other groups unchanged
	autoGroup := readTemplateProxies(t, templatePath, "自动选择")
	wantAuto := []string{"🇭🇰 HK-Premium", "🇸🇬 新加坡-01"}
	if strings.Join(autoGroup, ",") != strings.Join(wantAuto, ",") {
		t.Errorf("auto group proxies = %v, want %v", autoGroup, wantAuto)
	}
	useList := readTemplateUse(t, templatePath, "自动选择")
	if len(useList) != 1 || useList[0] != "external-sub" {
		t.Errorf("use list = %v, want [external-sub]", useList)
	}
}

// TestExternalSyncDeleteUpdatesTemplates 测试外部订阅删除节点时同步更新规则模板
func TestExternalSyncDeleteUpdatesTemplates(t *testing.T) {
	// Setup directories
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create subscription file
	subPath := filepath.Join(subscribeDir, "external.yaml")
	if err := os.WriteFile(subPath, []byte(externalSubYAML), 0644); err != nil {
		t.Fatal(err)
	}

	// Create template file
	templatePath := filepath.Join(templatesDir, "test.yaml")
	if err := os.WriteFile(templatePath, []byte(externalTemplateYAML), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a temporary manager for this test
	oldManager := globalTemplateSyncManager
	globalTemplateSyncManager = &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}
	defer func() { globalTemplateSyncManager = oldManager }()

	// Simulate external sync delete: remove 🇭🇰 香港-01
	nodeName := "🇭🇰 香港-01"

	// Call the functions that external sync would call
	if err := deleteNodeFromYAMLFiles(subscribeDir, nodeName); err != nil {
		t.Fatal(err)
	}
	// This is what we're testing - external sync now calls this
	if err := globalTemplateSyncManager.DeleteNodeFromTemplatesWithLock(nodeName); err != nil {
		t.Fatal(err)
	}

	// Verify template was updated - node removed from both groups
	mainGroup := readTemplateProxies(t, templatePath, "🚀 节点选择")
	wantMain := []string{"__PROXY_NODES__", "🇸🇬 新加坡-01", "DIRECT"}
	if strings.Join(mainGroup, ",") != strings.Join(wantMain, ",") {
		t.Errorf("main group proxies = %v, want %v", mainGroup, wantMain)
	}

	autoGroup := readTemplateProxies(t, templatePath, "自动选择")
	wantAuto := []string{"🇸🇬 新加坡-01"}
	if strings.Join(autoGroup, ",") != strings.Join(wantAuto, ",") {
		t.Errorf("auto group proxies = %v, want %v", autoGroup, wantAuto)
	}

	// Verify 'use' unchanged
	useList := readTemplateUse(t, templatePath, "自动选择")
	if len(useList) != 1 || useList[0] != "external-sub" {
		t.Errorf("use list = %v, want [external-sub]", useList)
	}

	// Verify DIRECT not removed
	if !contains(mainGroup, "DIRECT") {
		t.Error("DIRECT should not be removed")
	}

	// Verify __PROXY_NODES__ not removed
	if !contains(mainGroup, "__PROXY_NODES__") {
		t.Error("__PROXY_NODES__ should not be removed")
	}
}

// TestExternalSyncDoesNotCreateEmptyGroups 测试外部订阅删除节点后不会让空组补 REJECT
func TestExternalSyncDoesNotCreateEmptyGroups(t *testing.T) {
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Template with a group that only has one node
	singleNodeTemplate := `proxies:
  - name: __PROXY_NODES__
proxy-groups:
  - name: 仅一个节点的组
    type: select
    proxies:
      - 🇭🇰 香港-01
rules:
  - MATCH,仅一个节点的组
`

	templatePath := filepath.Join(templatesDir, "single.yaml")
	if err := os.WriteFile(templatePath, []byte(singleNodeTemplate), 0644); err != nil {
		t.Fatal(err)
	}

	oldManager := globalTemplateSyncManager
	globalTemplateSyncManager = &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}
	defer func() { globalTemplateSyncManager = oldManager }()

	// Delete the only node
	nodeName := "🇭🇰 香港-01"
	if err := globalTemplateSyncManager.DeleteNodeFromTemplatesWithLock(nodeName); err != nil {
		t.Fatal(err)
	}

	// Verify group is now empty, no REJECT added
	got := readTemplateProxies(t, templatePath, "仅一个节点的组")
	if len(got) != 0 {
		t.Errorf("group should be empty after delete, got %v", got)
	}

	// Verify group definition still exists
	content, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "仅一个节点的组") {
		t.Error("group definition should still exist")
	}
}

// Helper: check if slice contains string
func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// readTemplateUse reads the 'use' field from a proxy group
func readTemplateUse(t *testing.T, path string, groupName string) []string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var config map[string]any
	if err := yaml.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}

	groups, ok := config["proxy-groups"].([]any)
	if !ok {
		t.Fatal("no proxy-groups")
	}

	for _, g := range groups {
		group := g.(map[string]any)
		if group["name"] == groupName {
			use, ok := group["use"]
			if !ok {
				return nil
			}
			useList := use.([]any)
			result := make([]string, len(useList))
			for i, u := range useList {
				result[i] = u.(string)
			}
			return result
		}
	}

	t.Fatalf("group %s not found", groupName)
	return nil
}
