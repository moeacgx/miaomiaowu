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
