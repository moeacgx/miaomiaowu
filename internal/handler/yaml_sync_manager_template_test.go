package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const templateForSync = `proxies:
  - name: __PROXY_NODES__
proxy-groups:
  - name: 🚀 节点选择
    type: select
    proxies:
      - __PROXY_NODES__
      - 🇭🇰 HK-01
      - 🇭🇰 HK-02
      - DIRECT
  - name: 自动选择
    type: url-test
    proxies:
      - 🇭🇰 HK-01
      - 🇭🇰 HK-02
rules:
  - MATCH,🚀 节点选择
`

const subscriptionForSync = `proxies:
  - name: 🇭🇰 HK-01
    type: ss
    server: 1.1.1.1
    port: 443
    cipher: aes-128-gcm
    password: test
  - name: 🇭🇰 HK-02
    type: ss
    server: 2.2.2.2
    port: 443
    cipher: aes-128-gcm
    password: test2
proxy-groups:
  - name: 节点组
    type: select
    proxies:
      - 🇭🇰 HK-01
      - 🇭🇰 HK-02
rules:
  - MATCH,节点组
`

// TestYAMLSyncManager_RenameUpdatesTemplates tests that renaming a node updates both
// subscription YAML files and rule templates
func TestYAMLSyncManager_RenameUpdatesTemplates(t *testing.T) {
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create subscription file
	subPath := filepath.Join(subscribeDir, "sub.yaml")
	if err := os.WriteFile(subPath, []byte(subscriptionForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create template file
	templatePath := filepath.Join(templatesDir, "test.yaml")
	if err := os.WriteFile(templatePath, []byte(templateForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create manager and sync
	mgr := &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}

	newConfig := `{"name":"🇭🇰 香港-01","type":"ss","server":"1.1.1.1","port":443,"cipher":"aes-128-gcm","password":"test"}`
	if err := mgr.SyncNode("🇭🇰 HK-01", "🇭🇰 香港-01", newConfig); err != nil {
		t.Fatal(err)
	}

	// Check template was updated
	got := readTemplateProxies(t, templatePath, "🚀 节点选择")
	want := []string{"__PROXY_NODES__", "🇭🇰 香港-01", "🇭🇰 HK-02", "DIRECT"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("template proxies = %v, want %v", got, want)
	}

	// Check subscription was also updated
	subGot := readTemplateProxies(t, subPath, "节点组")
	subWant := []string{"🇭🇰 香港-01", "🇭🇰 HK-02"}
	if strings.Join(subGot, ",") != strings.Join(subWant, ",") {
		t.Errorf("subscription proxies = %v, want %v", subGot, subWant)
	}
}

// TestYAMLSyncManager_DeleteRemovesFromTemplates tests that deleting a node removes it
// from both subscription YAML files and rule templates
func TestYAMLSyncManager_DeleteRemovesFromTemplates(t *testing.T) {
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create subscription file
	subPath := filepath.Join(subscribeDir, "sub.yaml")
	if err := os.WriteFile(subPath, []byte(subscriptionForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create template file
	templatePath := filepath.Join(templatesDir, "test.yaml")
	if err := os.WriteFile(templatePath, []byte(templateForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create manager and delete
	mgr := &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}

	if err := mgr.DeleteNode("🇭🇰 HK-01"); err != nil {
		t.Fatal(err)
	}

	// Check template was updated
	got := readTemplateProxies(t, templatePath, "🚀 节点选择")
	want := []string{"__PROXY_NODES__", "🇭🇰 HK-02", "DIRECT"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("template proxies = %v, want %v", got, want)
	}

	// Check subscription was also updated
	subGot := readTemplateProxies(t, subPath, "节点组")
	subWant := []string{"🇭🇰 HK-02"}
	if strings.Join(subGot, ",") != strings.Join(subWant, ",") {
		t.Errorf("subscription proxies = %v, want %v", subGot, subWant)
	}
}

// TestYAMLSyncManager_BatchSyncUpdatesTemplates tests that batch sync updates templates
func TestYAMLSyncManager_BatchSyncUpdatesTemplates(t *testing.T) {
	subscribeDir := t.TempDir()
	templatesDir := filepath.Join(t.TempDir(), "rule_templates")
	if err := os.MkdirAll(templatesDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create subscription file
	subPath := filepath.Join(subscribeDir, "sub.yaml")
	if err := os.WriteFile(subPath, []byte(subscriptionForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create template file
	templatePath := filepath.Join(templatesDir, "test.yaml")
	if err := os.WriteFile(templatePath, []byte(templateForSync), 0644); err != nil {
		t.Fatal(err)
	}

	// Create manager and batch sync
	mgr := &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: templatesDir,
	}

	updates := []NodeUpdate{
		{
			OldName: "🇭🇰 HK-01",
			NewName: "🇭🇰 香港-01",
			ClashConfigJSON: `{"name":"🇭🇰 香港-01","type":"ss","server":"1.1.1.1","port":443,"cipher":"aes-128-gcm","password":"test"}`,
		},
		{
			OldName: "🇭🇰 HK-02",
			NewName: "🇭🇰 香港-02",
			ClashConfigJSON: `{"name":"🇭🇰 香港-02","type":"ss","server":"2.2.2.2","port":443,"cipher":"aes-128-gcm","password":"test2"}`,
		},
	}

	if err := mgr.BatchSyncNodes(updates); err != nil {
		t.Fatal(err)
	}

	// Check template was updated with both renames
	got := readTemplateProxies(t, templatePath, "🚀 节点选择")
	want := []string{"__PROXY_NODES__", "🇭🇰 香港-01", "🇭🇰 香港-02", "DIRECT"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("template proxies = %v, want %v", got, want)
	}

	// Check subscription was also updated
	subGot := readTemplateProxies(t, subPath, "节点组")
	subWant := []string{"🇭🇰 香港-01", "🇭🇰 香港-02"}
	if strings.Join(subGot, ",") != strings.Join(subWant, ",") {
		t.Errorf("subscription proxies = %v, want %v", subGot, subWant)
	}
}
