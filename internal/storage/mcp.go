package storage

import (
	"context"
	"errors"
)

// 只写入集合编辑器公开的字段，避免覆盖并发更新的请求头和健康检查设置。
func (r *TrafficRepository) UpdateCollectionSource(ctx context.Context, old, next ProxyProviderConfig) error {
	result, err := r.db.ExecContext(ctx, `UPDATE proxy_provider_configs
        SET external_subscription_id=?, filter=?, exclude_filter=?, updated_at=CURRENT_TIMESTAMP
        WHERE id=? AND username=? AND external_subscription_id=? AND COALESCE(filter,'')=? AND COALESCE(exclude_filter,'')=?
        AND EXISTS (SELECT 1 FROM external_subscriptions WHERE id=? AND username=?)`,
		next.ExternalSubscriptionID, next.Filter, next.ExcludeFilter, old.ID, old.Username, old.ExternalSubscriptionID, old.Filter, old.ExcludeFilter, next.ExternalSubscriptionID, old.Username)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return errors.New("集合或订阅来源已变更")
	}
	return nil
}

// 保留类型、启用状态和合并模式，按预览时的内容做条件更新。
func (r *TrafficRepository) UpdateRuleContent(ctx context.Context, old CustomRule, content string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE custom_rules SET content=?,updated_at=CURRENT_TIMESTAMP
        WHERE id=? AND content=? AND type=? AND mode=? AND enabled=? AND name=?`, content, old.ID, old.Content, old.Type, old.Mode, old.Enabled, old.Name)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return errors.New("自定义规则已变更")
	}
	return nil
}

// 仅更新目标订阅的覆写设置。读取后若管理页修改了同一组字段，条件更新会返回未命中。
func (r *TrafficRepository) UpdateSubscriptionOverrides(ctx context.Context, old, next SubscribeFile) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE subscribe_files
        SET auto_sync_custom_rules=?, selected_custom_rule_ids=?, selected_override_script_ids=?, updated_at=CURRENT_TIMESTAMP
        WHERE id=? AND name=? AND template_filename=? AND auto_sync_custom_rules=?
        AND COALESCE(json_extract(NULLIF(selected_custom_rule_ids,''), '$'), '[]')=?
        AND COALESCE(json_extract(NULLIF(selected_override_script_ids,''), '$'), '[]')=?`,
		next.AutoSyncCustomRules, serializeInt64Slice(next.SelectedCustomRuleIDs), serializeInt64Slice(next.SelectedOverrideScriptIDs),
		old.ID, old.Name, old.TemplateFilename, old.AutoSyncCustomRules,
		serializeInt64Slice(old.SelectedCustomRuleIDs), serializeInt64Slice(old.SelectedOverrideScriptIDs))
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
