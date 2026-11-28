package handler

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type pruneTestConfig struct {
	Proxies []struct {
		Name string `yaml:"name"`
	} `yaml:"proxies"`
	Groups []struct {
		Name    string   `yaml:"name"`
		Proxies []string `yaml:"proxies"`
		Use     []string `yaml:"use"`
	} `yaml:"proxy-groups"`
}

func parsePruneResult(t *testing.T, data []byte) pruneTestConfig {
	t.Helper()
	var cfg pruneTestConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("解析结果失败: %v\n%s", err, data)
	}
	return cfg
}

func groupProxies(cfg pruneTestConfig, name string) ([]string, bool) {
	for _, g := range cfg.Groups {
		if g.Name == name {
			return g.Proxies, true
		}
	}
	return nil, false
}

func TestPruneMissingGroupRefs_RemovesMissingKeepsExisting(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    proxies:
      - ghost-node
      - real-node
`
	out, removed, patched, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(patched) != 0 {
		t.Errorf("不应补丁空组: %v", patched)
	}
	if len(removed) != 1 || removed[0].Group != "g1" || removed[0].Count != 1 {
		t.Errorf("removed = %+v", removed)
	}
	got, _ := groupProxies(parsePruneResult(t, out), "g1")
	if len(got) != 1 || got[0] != "real-node" {
		t.Errorf("g1 proxies = %v, want [real-node]", got)
	}
	if strings.Contains(string(out), "ghost-node") {
		t.Error("ghost-node 仍在输出里")
	}
}

func TestPruneMissingGroupRefs_KeepsGroupRefs(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: outer
    type: select
    proxies:
      - inner
      - ghost
  - name: inner
    type: select
    proxies:
      - real-node
`
	out, _, _, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := groupProxies(parsePruneResult(t, out), "outer")
	if len(got) != 1 || got[0] != "inner" {
		t.Errorf("outer proxies = %v, want [inner]", got)
	}
}

func TestPruneMissingGroupRefs_KeepsBuiltins(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    proxies:
      - DIRECT
      - REJECT
      - REJECT-DROP
      - PASS
      - ghost
      - real-node
`
	out, removed, _, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].Count != 1 {
		t.Errorf("removed = %+v", removed)
	}
	got, _ := groupProxies(parsePruneResult(t, out), "g1")
	want := []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "real-node"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("g1 proxies = %v, want %v", got, want)
	}
}

func TestPruneMissingGroupRefs_EmptiedGroupBecomesReject(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: all-missing
    type: select
    proxies:
      - ghost1
      - ghost2
  - name: ok
    type: select
    proxies:
      - real-node
`
	out, removed, patched, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(patched) != 1 || patched[0] != "all-missing" {
		t.Errorf("patched = %v, want [all-missing]", patched)
	}
	if len(removed) != 1 || removed[0].Group != "all-missing" || removed[0].Count != 2 {
		t.Errorf("removed = %+v", removed)
	}
	cfg := parsePruneResult(t, out)
	got, _ := groupProxies(cfg, "all-missing")
	if len(got) != 1 || got[0] != "REJECT" {
		t.Errorf("all-missing proxies = %v, want [REJECT]", got)
	}
	ok, _ := groupProxies(cfg, "ok")
	if len(ok) != 1 || ok[0] != "real-node" {
		t.Errorf("ok proxies = %v", ok)
	}
}

func TestPruneMissingGroupRefs_UseProvidersNotPruned(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    use:
      - my-provider
    proxies:
      - ghost
      - real-node
  - name: only-use
    type: select
    use:
      - my-provider
`
	out, removed, patched, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(patched) != 0 {
		t.Errorf("有 use 的组不应被补丁: %v", patched)
	}
	if len(removed) != 1 || removed[0].Count != 1 {
		t.Errorf("removed = %+v", removed)
	}
	cfg := parsePruneResult(t, out)
	for _, g := range cfg.Groups {
		if len(g.Use) != 1 || g.Use[0] != "my-provider" {
			t.Errorf("组 %s 的 use = %v, want [my-provider]", g.Name, g.Use)
		}
	}
}

func TestPruneMissingGroupRefs_NothingToDoKeepsInput(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    proxies:
      - real-node
      - DIRECT
`
	out, removed, patched, err := pruneMissingGroupRefs([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != input || len(removed) != 0 || len(patched) != 0 {
		t.Errorf("无需清理时应原样返回: removed=%v patched=%v", removed, patched)
	}
}

// ==================== cleanseProxyGroupsBeforeWrite 测试集合 ====================

func TestCleanseProxyGroupsBeforeWrite_RemovesMissingKeepsExisting(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    proxies:
      - ghost-node
      - real-node
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	cfg := parsePruneResult(t, out)
	got, _ := groupProxies(cfg, "g1")
	if len(got) != 1 || got[0] != "real-node" {
		t.Errorf("g1 proxies = %v, want [real-node]", got)
	}
	if strings.Contains(string(out), "ghost-node") {
		t.Error("ghost-node 仍在输出里")
	}
}

func TestCleanseProxyGroupsBeforeWrite_KeepsExistingGroupRef(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: outer
    type: select
    proxies:
      - inner
      - ghost
  - name: inner
    type: select
    proxies:
      - real-node
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := groupProxies(parsePruneResult(t, out), "outer")
	if len(got) != 1 || got[0] != "inner" {
		t.Errorf("outer proxies = %v, want [inner]", got)
	}
}

func TestCleanseProxyGroupsBeforeWrite_KeepsDIRECTREJECT(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    proxies:
      - DIRECT
      - REJECT
      - REJECT-DROP
      - PROXY
      - PASS
      - ghost
      - real-node
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := groupProxies(parsePruneResult(t, out), "g1")
	want := []string{"DIRECT", "REJECT", "REJECT-DROP", "PROXY", "PASS", "real-node"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("g1 proxies = %v, want %v", got, want)
	}
}

func TestCleanseProxyGroupsBeforeWrite_EmptyGroupBecomesReject(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: all-missing
    type: select
    proxies:
      - ghost1
      - ghost2
  - name: ok
    type: select
    proxies:
      - real-node
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	cfg := parsePruneResult(t, out)
	got, _ := groupProxies(cfg, "all-missing")
	if len(got) != 1 || got[0] != "REJECT" {
		t.Errorf("all-missing proxies = %v, want [REJECT]", got)
	}
	ok, _ := groupProxies(cfg, "ok")
	if len(ok) != 1 || ok[0] != "real-node" {
		t.Errorf("ok proxies = %v", ok)
	}
}

func TestCleanseProxyGroupsBeforeWrite_PreservesUse(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: g1
    type: select
    use:
      - my-provider
    proxies:
      - ghost
      - real-node
  - name: only-use
    type: select
    use:
      - my-provider
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	cfg := parsePruneResult(t, out)
	for _, g := range cfg.Groups {
		if len(g.Use) != 1 || g.Use[0] != "my-provider" {
			t.Errorf("组 %s 的 use = %v, want [my-provider]", g.Name, g.Use)
		}
	}
}

func TestCleanseProxyGroupsBeforeWrite_AlreadyEmptyGroupBecomesReject(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
proxy-groups:
  - name: empty-group
    type: select
  - name: ok
    type: select
    proxies:
      - real-node
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	cfg := parsePruneResult(t, out)
	got, _ := groupProxies(cfg, "empty-group")
	if len(got) != 1 || got[0] != "REJECT" {
		t.Errorf("empty-group proxies = %v, want [REJECT]", got)
	}
}

func TestCleanseProxyGroupsBeforeWrite_NoProxyGroupsReturnAsIs(t *testing.T) {
	input := `proxies:
  - name: real-node
    type: ss
    server: 1.2.3.4
    port: 443
`
	out, err := cleanseProxyGroupsBeforeWrite([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != input {
		t.Errorf("无 proxy-groups 时应原样返回")
	}
}

func TestCleanseProxyGroupsBeforeWrite_EmptyInput(t *testing.T) {
	out, err := cleanseProxyGroupsBeforeWrite([]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("空输入应返回空")
	}
}

