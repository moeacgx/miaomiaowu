package handler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"
	"miaomiaowu/internal/auth"
)

type mcpEmpty struct{}
type mcpTarget struct {
	Target string `json:"target" jsonschema:"模板文件名或十进制规则、集合编号，使用对应 list 返回的 target"`
}
type mcpEdit struct {
	Target  string `json:"target" jsonschema:"对应 list 返回的 target"`
	Content string `json:"content" jsonschema:"完整的新版 YAML，保留所有脱敏占位符"`
	Version string `json:"version" jsonschema:"get 返回的原始版本"`
}
type mcpSave struct {
	mcpEdit
	Preview   string `json:"preview" jsonschema:"同一内容的预览结果中返回的 preview"`
	RequestID string `json:"request_id" jsonschema:"本次写入唯一编号，重试时保持一致"`
}
type mcpRefresh struct {
	ID        int64  `json:"id" jsonschema:"订阅编号"`
	RequestID string `json:"request_id"`
}
type mcpTrace struct {
	Target string `json:"target" jsonschema:"Clash 模板文件名"`
	Domain string `json:"domain" jsonschema:"待分析的纯域名"`
}
type mcpItem struct {
	Target string `json:"target"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}
type mcpSubscription struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Template string `json:"template"`
}

func (h *AgentMCP) register(s *mcp.Server) {
	addAgentTool(h, s, "mmw_context", "查看当前身份、密钥权限和可用工具。", "read", func(ctx context.Context, _ mcpEmpty) (any, error) {
		k := ctx.Value(mcpIdentity{}).(agentKey)
		available := []string{}
		for name, t := range h.tools {
			if slices.Contains(k.Scopes, t.Scope) {
				available = append(available, name)
			}
		}
		slices.Sort(available)
		return map[string]any{"account": k.Owner, "scopes": k.Scopes, "expires": k.Expires, "tools": available}, nil
	})
	for kind, label := range map[string]string{"template": "Clash YAML 模板", "rule": "自定义规则", "collection": "代理集合"} {
		prefix := "mmw_" + kind + "_"
		addAgentTool(h, s, prefix+"list", "列出"+label+"及目标编号。", "read", func(ctx context.Context, _ mcpEmpty) (any, error) { return h.items(ctx, kind) })
		addAgentTool(h, s, prefix+"get", "读取"+label+"的脱敏内容和版本。保留脱敏占位符。", "read", func(ctx context.Context, in mcpTarget) (any, error) {
			doc, err := h.document(ctx, kind, in.Target)
			if err != nil {
				return nil, err
			}
			return doc, nil
		})
		addAgentTool(h, s, prefix+"preview", "校验"+label+"，查看差异和关联订阅，返回保存所需的 preview。", "read", func(ctx context.Context, in mcpEdit) (any, error) {
			return h.edit(ctx, kind, in, "", false)
		})
		addAgentTool(h, s, prefix+"save", "按预览保存"+label+"，不触发订阅刷新。", kind, func(ctx context.Context, in mcpSave) (any, error) {
			return h.edit(ctx, kind, in.mcpEdit, in.Preview, true)
		})
	}
	addAgentTool(h, s, "mmw_route_trace", "按模板顺序静态分析域名分流。规则集、IP 和运行时条件可能使结果不确定。", "read", h.trace)
	addAgentTool(h, s, "mmw_subscription_list", "列出绑定模板的订阅及其编号。", "read", func(ctx context.Context, _ mcpEmpty) (any, error) { return h.linked(ctx, "", "", 0) })
	addAgentTool(h, s, "mmw_subscription_override_get", "读取指定订阅的覆写开关、所选规则和脚本编号及版本。脚本编号包含全部已选类型，下发时只筛选获取后脚本。开关开启时，空列表表示该类全部已启用项。", "read", h.getSubscriptionOverride)
	addAgentTool(h, s, "mmw_subscription_override_preview", "预览关闭一条订阅的自动覆写并清空规则和脚本选择，返回保存所需的 preview。", "read", func(ctx context.Context, in mcpOverrideEdit) (any, error) {
		return h.editSubscriptionOverride(ctx, in, "", false)
	})
	addAgentTool(h, s, "mmw_subscription_override_save", "按预览关闭指定订阅的覆写并清空两类选择。保留共享规则和脚本，按需另行调用 mmw_subscription_refresh。", "subscription_override", func(ctx context.Context, in mcpOverrideSave) (any, error) {
		return h.editSubscriptionOverride(ctx, in.mcpOverrideEdit, in.Preview, true)
	})
	addAgentTool(h, s, "mmw_subscription_refresh", "从绑定模板重新生成指定订阅。只刷新一个订阅。", "refresh", h.refresh)
}

func clashFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return (ext == ".yaml" || ext == ".yml") && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\:`) && !strings.Contains(name, "..")
}

func (h *AgentMCP) items(ctx context.Context, kind string) (any, error) {
	list := []mcpItem{}
	switch kind {
	case "template":
		files, err := os.ReadDir("rule_templates")
		if err != nil {
			return nil, errors.New("无法读取模板目录")
		}
		for _, f := range files {
			if f.Type().IsRegular() && clashFile(f.Name()) {
				list = append(list, mcpItem{f.Name(), f.Name(), "Clash"})
			}
		}
	case "rule":
		rules, err := h.repo.ListCustomRules(ctx, "")
		if err != nil {
			return nil, errors.New("读取自定义规则失败")
		}
		for _, r := range rules {
			list = append(list, mcpItem{strconv.FormatInt(r.ID, 10), r.Name, r.Type})
		}
	case "collection":
		configs, err := h.repo.ListProxyProviderConfigs(ctx, auth.UsernameFromContext(ctx))
		if err != nil {
			return nil, errors.New("读取代理集合失败")
		}
		for _, c := range configs {
			list = append(list, mcpItem{strconv.FormatInt(c.ID, 10), c.Name, c.ProcessMode})
		}
	}
	return list, nil
}

func (h *AgentMCP) linked(ctx context.Context, kind, target string, id int64) ([]mcpSubscription, error) {
	files, err := h.repo.ListSubscribeFiles(ctx)
	if err != nil {
		return nil, errors.New("无法读取关联订阅")
	}
	list := []mcpSubscription{}
	for _, f := range files {
		switch kind {
		case "template":
			if f.TemplateFilename != target {
				continue
			}
		case "rule":
			if !f.AutoSyncCustomRules || len(f.SelectedCustomRuleIDs) > 0 && !slices.Contains(f.SelectedCustomRuleIDs, id) {
				continue
			}
		case "collection":
			if !clashFile(f.TemplateFilename) {
				continue
			}
			data, err := readClashTemplate(f.TemplateFilename)
			if err != nil {
				continue
			}
			var config struct {
				Groups []struct {
					Use []string `yaml:"use"`
				} `yaml:"proxy-groups"`
			}
			if yaml.Unmarshal(data, &config) != nil {
				continue
			}
			found := false
			for _, group := range config.Groups {
				if slices.Contains(group.Use, target) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		default:
			if !clashFile(f.TemplateFilename) {
				continue
			}
		}
		list = append(list, mcpSubscription{f.ID, f.Name, f.TemplateFilename})
	}
	return list, nil
}

func readClashTemplate(name string) ([]byte, error) {
	if !clashFile(name) {
		return nil, errors.New("请选择列表中的 Clash YAML 模板")
	}
	path := filepath.Join("rule_templates", name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil, errors.New("模板不存在或超过 2 MiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("读取模板失败")
	}
	return data, nil
}

func (h *AgentMCP) refresh(ctx context.Context, in mcpRefresh) (any, error) {
	file, err := h.repo.GetSubscribeFileByID(ctx, in.ID)
	if err != nil || !clashFile(file.TemplateFilename) || !filepath.IsLocal(file.Filename) || strings.ContainsAny(file.Filename, `/\:`) {
		return nil, errors.New("请选择绑定 Clash 模板的有效订阅")
	}
	if _, err := readClashTemplate(file.TemplateFilename); err != nil {
		return nil, err
	}
	if err := (&subscribeFilesHandler{repo: h.repo}).regenerateFromTemplate(ctx, auth.UsernameFromContext(ctx), file); err != nil {
		return nil, errors.New("重新生成订阅失败，请检查模板与订阅的节点选择")
	}
	return map[string]any{"ok": true, "id": file.ID, "name": file.Name}, nil
}

func (h *AgentMCP) trace(_ context.Context, in mcpTrace) (any, error) {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Domain), "."))
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " /:,?#") {
		return nil, errors.New("请填写纯域名，例如 www.youtube.com")
	}
	data, err := readClashTemplate(in.Target)
	if err != nil {
		return nil, err
	}
	var config struct {
		Rules []string `yaml:"rules"`
	}
	if yaml.Unmarshal(data, &config) != nil {
		return nil, errors.New("模板规则无法解析")
	}
	skipped := 0
	for i, line := range config.Rules {
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			skipped++
			continue
		}
		kind := strings.ToUpper(strings.TrimSpace(parts[0]))
		value := strings.ToLower(strings.TrimSpace(parts[1]))
		match := false
		policy := 2
		switch kind {
		case "DOMAIN":
			match = host == value
		case "DOMAIN-SUFFIX":
			match = host == value || strings.HasSuffix(host, "."+value)
		case "DOMAIN-KEYWORD":
			match = strings.Contains(host, value)
		case "DOMAIN-REGEX":
			match, err = regexp.MatchString(strings.TrimSpace(parts[1]), host)
			if err != nil {
				skipped++
				continue
			}
		case "MATCH":
			match = true
			policy = 1
		default:
			skipped++
			continue
		}
		if !match {
			continue
		}
		if len(parts) <= policy {
			skipped++
			continue
		}
		note := "模板静态命中，未计算订阅覆写和本机选中节点"
		if skipped > 0 {
			note = fmt.Sprintf("前面有 %d 条需规则集、IP 等信息的规则，仅为候选结果", skipped)
		}
		return map[string]any{"line": i + 1, "rule": line, "policy": strings.TrimSpace(parts[policy]), "uncertain": skipped > 0, "note": note}, nil
	}
	return map[string]any{"uncertain": skipped > 0, "note": "没有找到可静态匹配的域名规则"}, nil
}
