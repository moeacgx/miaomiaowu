package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
	"miaomiaowu/internal/auth"
	"miaomiaowu/internal/storage"
)

type collectionFields struct {
	Source  int64  `yaml:"external_subscription_id"`
	Filter  string `yaml:"filter"`
	Exclude string `yaml:"exclude_filter"`
}

type agentDocument struct {
	Name       string           `json:"name"`
	Type       string           `json:"type"`
	Version    string           `json:"version"`
	Content    string           `json:"content"`
	Sources    map[int64]string `json:"sources,omitempty"`
	Mode       string           `json:"mode,omitempty"`
	Enabled    *bool            `json:"enabled,omitempty"`
	original   string
	rule       *storage.CustomRule
	collection *storage.ProxyProviderConfig
	redactions map[string]string
}

// 按原行隐藏凭据与私有链接，避免对整个模板重新编码并丢失注释和排序。
var privateLine = regexp.MustCompile(`(?i)(^|[,{[:space:]-])["']?(pass(word|wd)|uuid|secret|token|authorization|cookie|api[-_]?key|private[-_]?key|client[-_]?key|authentication|headers?|auth|username|psk|server|cipher|credential|proxy-providers|external-controller[-a-z]*|external-ui-url|client-fingerprint|short-id|pre-shared-key|access-key|session-token|bearer-token)["']?[[:blank:]]*:|://[^/[:space:]]+@|https?://[^[:space:]]+[?]|(ss|ssr|vmess|vless|trojan|hysteria2|tuic)://|-----BEGIN .*PRIVATE KEY`)

func (doc *agentDocument) mask() {
	lines := strings.Split(doc.original, "\n")
	doc.redactions = map[string]string{}
	indent := -1
	for i, line := range lines {
		clean := strings.TrimLeft(line, " \t")
		spaces := len(line) - len(clean)
		if clean == "" {
			continue
		}
		if spaces < indent || spaces == indent && !strings.HasPrefix(clean, "- ") {
			indent = -1
		}
		if indent < 0 && !privateLine.MatchString(line) {
			continue
		}
		if indent < 0 {
			indent = spaces
		}
		marker := fmt.Sprintf("%s# <mmw-private-%d>", line[:spaces], i+1)
		doc.redactions[marker] = line
		lines[i] = marker
	}
	doc.Content = strings.Join(lines, "\n")
}

func (doc *agentDocument) restore(content string) (string, error) {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if original, ok := doc.redactions[line]; ok {
			lines[i] = original
			delete(doc.redactions, line)
		} else if strings.Contains(line, "<mmw-private-") {
			return "", errors.New("请保留原有脱敏行，不要复制或修改占位符")
		}
	}
	if len(doc.redactions) > 0 {
		return "", errors.New("请保留全部脱敏行")
	}
	return strings.Join(lines, "\n"), nil
}

func (h *AgentMCP) document(ctx context.Context, kind, target string) (*agentDocument, error) {
	owner := auth.UsernameFromContext(ctx)
	id, _ := strconv.ParseInt(target, 10, 64)
	doc := &agentDocument{Type: kind, Name: target}
	switch kind {
	case "template":
		data, err := readClashTemplate(target)
		if err != nil {
			return nil, err
		}
		doc.original = string(data)
	case "rule":
		rule, err := h.repo.GetCustomRule(ctx, id)
		if err != nil {
			return nil, errors.New("找不到自定义规则")
		}
		doc.rule = rule
		doc.Name, doc.Type, doc.Mode, doc.Enabled, doc.original = rule.Name, rule.Type, rule.Mode, &rule.Enabled, rule.Content
	case "collection":
		c, err := h.repo.GetProxyProviderConfig(ctx, id)
		if err != nil || c == nil || c.Username != owner {
			return nil, errors.New("找不到当前账号的代理集合")
		}
		doc.Name, doc.Mode, doc.collection = c.Name, c.ProcessMode, c
		data, err := yaml.Marshal(collectionFields{c.ExternalSubscriptionID, c.Filter, c.ExcludeFilter})
		if err != nil {
			return nil, err
		}
		doc.original = string(data)
		subs, err := h.repo.ListExternalSubscriptions(ctx, owner)
		if err != nil {
			return nil, errors.New("读取订阅来源失败")
		}
		doc.Sources = map[int64]string{}
		for _, sub := range subs {
			doc.Sources[sub.ID] = sub.Name
		}
	}
	doc.mask()
	enabled := doc.Enabled != nil && *doc.Enabled
	doc.Version = mcpDigest(strings.Join([]string{kind, target, doc.Name, doc.Type, doc.Mode, strconv.FormatBool(enabled), doc.original}, "\x00"))
	return doc, nil
}

func changedLines(before, after string) map[string]any {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	return map[string]any{"line": start + 1, "removed": a[start:endA], "added": b[start:endB]}
}

func (h *AgentMCP) edit(ctx context.Context, kind string, in mcpEdit, preview string, save bool) (any, error) {
	doc, err := h.document(ctx, kind, in.Target)
	if err != nil {
		return nil, err
	}
	if in.Version != doc.Version {
		return nil, errors.New("内容已变更，请重新读取并预览")
	}
	if len(in.Content) > 2<<20 || strings.TrimSpace(in.Content) == "" {
		return nil, errors.New("内容不能为空或超过 2 MiB")
	}
	content, err := doc.restore(in.Content)
	if err != nil {
		return nil, err
	}
	if content == doc.original {
		return nil, errors.New("内容没有变化")
	}
	proof := previewProof(ctx, doc.Version, content)
	if save && preview != proof {
		return nil, errors.New("预览与提交不一致，请重新预览")
	}
	var root any
	decoder := yaml.NewDecoder(strings.NewReader(content))
	if decoder.Decode(&root) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("请提供单个有效的 YAML 文档")
	}
	fields, _ := root.(map[string]any)
	note := "校验通过"
	var commit func() error
	switch kind {
	case "template":
		if len(fields) == 0 {
			return nil, errors.New("Clash 模板应为 YAML 对象")
		}
		result, err := NewTemplateV3Handler(h.repo).validateClashTemplate(ctx, auth.UsernameFromContext(ctx), content)
		if err != nil {
			return nil, errors.New("无法生成 Clash 配置，请检查模板和节点引用")
		}
		if !result.Valid {
			if len(result.Issues) > 0 {
				return nil, errors.New(result.Issues[0].Reason)
			}
			return nil, errors.New(result.Message)
		}
		commit = func() error { return replaceClashTemplate(in.Target, doc.original, content) }
	case "rule":
		block := root
		if inner, present := fields[doc.Type]; present {
			block = inner
		}
		if doc.Type == "rules" {
			rules, ok := block.([]any)
			if !ok || len(rules) == 0 {
				return nil, errors.New("请提供非空的 rules 列表")
			}
			for i, rule := range rules {
				line, ok := rule.(string)
				if !ok || !strings.Contains(line, ",") {
					return nil, fmt.Errorf("第 %d 条规则格式无效", i+1)
				}
			}
		} else if m, ok := block.(map[string]any); !ok || len(m) == 0 {
			return nil, errors.New("DNS 或规则集应为非空映射")
		}
		note = "规则结构校验通过。启用的规则会在客户端下次拉取已开启覆写的订阅时应用"
		commit = func() error { return h.repo.UpdateRuleContent(ctx, *doc.rule, content) }
	case "collection":
		var cfg collectionFields
		decoder = yaml.NewDecoder(strings.NewReader(content))
		decoder.KnownFields(true)
		if decoder.Decode(&cfg) != nil {
			return nil, errors.New("请检查订阅来源和过滤字段")
		}
		if _, ok := doc.Sources[cfg.Source]; !ok {
			return nil, errors.New("订阅来源必须属于当前账号")
		}
		for _, expr := range []string{cfg.Filter, cfg.Exclude} {
			if _, err := regexp.Compile(expr); err != nil {
				return nil, errors.New("过滤正则无效")
			}
		}
		note = "集合校验通过。关联列表按名称匹配，已保存的模板副本保留原有设置"
		commit = func() error {
			next := *doc.collection
			next.ExternalSubscriptionID, next.Filter, next.ExcludeFilter = cfg.Source, cfg.Filter, cfg.Exclude
			if err := h.repo.UpdateCollectionSource(ctx, *doc.collection, next); err != nil {
				return err
			}
			GetProxyProviderCache().Delete(next.ID)
			return nil
		}
	}
	if save {
		if err := commit(); err != nil {
			return nil, errors.New("保存失败，请重新读取并核对版本和权限")
		}
		return map[string]any{"ok": true, "message": "已保存，未主动刷新订阅。" + note}, nil
	}
	id, _ := strconv.ParseInt(in.Target, 10, 64)
	linked, err := h.linked(ctx, kind, doc.Name, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"preview": proof, "diff": changedLines(doc.Content, in.Content), "subscriptions": linked, "message": note}, nil
}

// 网页和 MCP 共用模板提交锁。MCP 校验期间若网页已保存，拒绝覆盖新内容。
var templateWriteMu sync.Mutex

func replaceClashTemplate(name, previous, content string) error {
	templateWriteMu.Lock()
	defer templateWriteMu.Unlock()
	current, err := readClashTemplate(name)
	if err != nil || string(current) != previous {
		return errors.New("模板版本已变化")
	}
	file, err := os.CreateTemp("rule_templates", ".mcp-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(content)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join("rule_templates", name))
}
