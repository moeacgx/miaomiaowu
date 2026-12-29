package handler

import (
	"context"
	"encoding/json"
	"errors"

	"miaomiaowu/internal/storage"
)

type mcpSubscriptionID struct {
	ID int64 `json:"id" jsonschema:"mmw_subscription_list 返回的订阅编号"`
}

type mcpOverrideEdit struct {
	mcpSubscriptionID
	Mode    string `json:"mode" jsonschema:"仅支持 off，关闭自动覆写并清空规则和脚本选择"`
	Version string `json:"version" jsonschema:"mmw_subscription_override_get 返回的版本"`
}

type mcpOverrideSave struct {
	mcpOverrideEdit
	Preview   string `json:"preview" jsonschema:"同一订阅、版本和模式的预览凭证"`
	RequestID string `json:"request_id" jsonschema:"本次写入唯一编号，重试时保持一致"`
}

type mcpOverrideState struct {
	AutoSyncCustomRules       bool    `json:"auto_sync_custom_rules"`
	SelectedCustomRuleIDs     []int64 `json:"selected_custom_rule_ids"`
	SelectedOverrideScriptIDs []int64 `json:"selected_override_script_ids"`
	RuleMode                  string  `json:"rule_mode"`
	PostFetchScriptMode       string  `json:"post_fetch_script_mode"`
}

type mcpOverrideDocument struct {
	mcpSubscription
	mcpOverrideState
	Version string `json:"version,omitempty"`
}

// 下发时规则和获取后脚本分别筛选，各自的空列表都表示应用该类全部已启用项。
func overrideSelectionMode(enabled bool, ids []int64) string {
	if !enabled {
		return "off"
	}
	if len(ids) == 0 {
		return "all_enabled"
	}
	return "selected"
}

func describeSubscriptionOverride(file storage.SubscribeFile) mcpOverrideDocument {
	data := convertSubscribeFile(file)
	doc := mcpOverrideDocument{
		mcpSubscription: mcpSubscription{ID: file.ID, Name: file.Name, Template: file.TemplateFilename},
		mcpOverrideState: mcpOverrideState{
			AutoSyncCustomRules:       data.AutoSyncCustomRules,
			SelectedCustomRuleIDs:     data.SelectedCustomRuleIDs,
			SelectedOverrideScriptIDs: data.SelectedOverrideScriptIDs,
			RuleMode:                  overrideSelectionMode(data.AutoSyncCustomRules, data.SelectedCustomRuleIDs),
			PostFetchScriptMode:       overrideSelectionMode(data.AutoSyncCustomRules, data.SelectedOverrideScriptIDs),
		},
	}
	// 版本绑定订阅身份和覆写内容，节点、流量等无关设置可以独立更新。
	content, _ := json.Marshal(doc)
	doc.Version = mcpDigest("subscription_override\x00" + string(content))
	return doc
}

func (h *AgentMCP) overrideTarget(ctx context.Context, id int64) (storage.SubscribeFile, error) {
	file, err := h.repo.GetSubscribeFileByID(ctx, id)
	if err != nil || !clashFile(file.TemplateFilename) {
		return storage.SubscribeFile{}, errors.New("请选择绑定 Clash 模板的有效订阅")
	}
	return file, nil
}

func (h *AgentMCP) getSubscriptionOverride(ctx context.Context, in mcpSubscriptionID) (any, error) {
	file, err := h.overrideTarget(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	return describeSubscriptionOverride(file), nil
}

func (h *AgentMCP) editSubscriptionOverride(ctx context.Context, in mcpOverrideEdit, preview string, save bool) (any, error) {
	if in.Mode != "off" {
		return nil, errors.New("仅支持 mode 为 off，关闭指定订阅的覆写")
	}
	file, err := h.overrideTarget(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	before := describeSubscriptionOverride(file)
	if in.Version != before.Version {
		return nil, errors.New("订阅覆写已变更，请重新读取并预览")
	}
	if !before.AutoSyncCustomRules && len(before.SelectedCustomRuleIDs) == 0 && len(before.SelectedOverrideScriptIDs) == 0 {
		return nil, errors.New("订阅覆写已关闭且选择为空，无需重复保存")
	}
	proof := previewProof(ctx, before.Version, "subscription_override:"+in.Mode)
	next := file
	next.AutoSyncCustomRules = false
	next.SelectedCustomRuleIDs = nil
	next.SelectedOverrideScriptIDs = nil
	after := describeSubscriptionOverride(next)
	if !save {
		return map[string]any{"id": file.ID, "before": before.mcpOverrideState, "after": after.mcpOverrideState, "preview": proof}, nil
	}
	if preview != proof {
		return nil, errors.New("预览与提交不一致，请重新预览")
	}
	updated, err := h.repo.UpdateSubscriptionOverrides(ctx, file, next)
	if err != nil {
		return nil, errors.New("保存订阅覆写失败")
	}
	if !updated {
		return nil, errors.New("订阅覆写已变更，请重新读取并预览")
	}
	return struct {
		mcpOverrideDocument
		OK        bool `json:"ok"`
		Refreshed bool `json:"refreshed"`
	}{mcpOverrideDocument: after, OK: true, Refreshed: false}, nil
}
