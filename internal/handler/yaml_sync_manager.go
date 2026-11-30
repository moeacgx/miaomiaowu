package handler

import (
	"miaomiaowu/internal/logger"
	"sync"
)

// YAMLSyncManager manages concurrent access to YAML subscription files and rule templates
type YAMLSyncManager struct {
	mu           sync.Mutex
	subscribeDir string
	templatesDir string
}

// NewYAMLSyncManager creates a new YAML sync manager
func NewYAMLSyncManager(subscribeDir string) *YAMLSyncManager {
	return &YAMLSyncManager{
		subscribeDir: subscribeDir,
		templatesDir: "rule_templates",
	}
}

// SyncNode synchronizes a node update to YAML files and rule templates with proper locking
func (m *YAMLSyncManager) SyncNode(oldNodeName, newNodeName string, clashConfigJSON string) error {
	if m.subscribeDir == "" {
		return nil // No-op if subscribe directory is not configured
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	logger.Info("[YAML同步] 开始同步节点", "old_name", oldNodeName, "new_name", newNodeName)

	// Sync to subscription YAML files
	err := syncNodeToYAMLFiles(m.subscribeDir, oldNodeName, newNodeName, clashConfigJSON)
	if err != nil {
		logger.Info("[YAML同步] 节点同步失败", "node_name", oldNodeName, "error", err)
	} else {
		logger.Info("[YAML同步] 节点同步成功", "node_name", newNodeName)
	}

	// If node was renamed, also update rule templates
	if oldNodeName != newNodeName {
		if err := syncNodeNameInTemplates(m.templatesDir, oldNodeName, newNodeName); err != nil {
			logger.Info("[YAML同步] 模板同步失败", "node_name", oldNodeName, "error", err)
		}
	}

	return err
}

// DeleteNode deletes a node from YAML files and rule templates with proper locking
func (m *YAMLSyncManager) DeleteNode(nodeName string) error {
	if m.subscribeDir == "" {
		return nil // No-op if subscribe directory is not configured
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	logger.Info("[YAML同步] 开始删除节点", "node_name", nodeName)

	// Delete from subscription YAML files
	affectedFiles, err := deleteNodeFromYAMLFilesWithLog(m.subscribeDir, nodeName)
	if err != nil {
		logger.Info("[YAML同步] 节点删除失败", "node_name", nodeName, "error", err)
	} else if len(affectedFiles) > 0 {
		logger.Info("[YAML同步] 节点删除成功", "node_name", nodeName, "affected_count", len(affectedFiles), "files", affectedFiles)
	} else {
		logger.Info("[YAML同步] 节点未在任何订阅文件中找到", "node_name", nodeName)
	}

	// Also delete from rule templates
	if err := deleteNodeFromTemplates(m.templatesDir, nodeName); err != nil {
		logger.Info("[YAML同步] 模板删除失败", "node_name", nodeName, "error", err)
	}

	return err
}

// BatchDeleteNodes efficiently deletes multiple nodes with a single lock
func (m *YAMLSyncManager) BatchDeleteNodes(nodeNames []string) error {
	if m.subscribeDir == "" || len(nodeNames) == 0 {
		return nil // No-op if subscribe directory is not configured or no nodes to delete
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	logger.Info("[YAML同步] 开始批量删除节点", "count", len(nodeNames))

	totalAffectedFiles := make(map[string]int) // 文件名 -> 删除的节点数
	successCount := 0
	failCount := 0

	// Delete all nodes from subscription files in a single locked operation
	for _, nodeName := range nodeNames {
		affectedFiles, err := deleteNodeFromYAMLFilesWithLog(m.subscribeDir, nodeName)
		if err != nil {
			logger.Info("[YAML同步] 批量删除中节点失败", "node_name", nodeName, "error", err)
			failCount++
			continue
		}

		if len(affectedFiles) > 0 {
			successCount++
			for _, fileName := range affectedFiles {
				totalAffectedFiles[fileName]++
			}
		}
	}

	// 输出批量删除摘要
	if len(totalAffectedFiles) > 0 {
		logger.Info("[YAML同步] 批量删除完成", "success_count", successCount, "fail_count", failCount, "affected_files", len(totalAffectedFiles))
		for fileName, count := range totalAffectedFiles {
			logger.Info("[YAML同步] 文件删除统计", "filename", fileName, "deleted_count", count)
		}
	} else {
		logger.Info("[YAML同步] 批量删除完成但未找到节点", "count", len(nodeNames))
	}

	// Also delete from rule templates
	for _, nodeName := range nodeNames {
		if err := deleteNodeFromTemplates(m.templatesDir, nodeName); err != nil {
			logger.Info("[YAML同步] 模板删除失败", "node_name", nodeName, "error", err)
		}
	}

	return nil
}

// NodeUpdate 表示单个节点的更新信息
type NodeUpdate struct {
	OldName         string
	NewName         string
	ClashConfigJSON string
}

// BatchSyncNodes efficiently syncs multiple node updates with a single lock
// 批量同步多个节点更新，只读写 YAML 文件一次
func (m *YAMLSyncManager) BatchSyncNodes(updates []NodeUpdate) error {
	if m.subscribeDir == "" || len(updates) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	logger.Info("[YAML同步] 开始批量同步节点", "count", len(updates))

	err := batchSyncNodesToYAMLFiles(m.subscribeDir, updates)
	if err != nil {
		logger.Info("[YAML同步] 批量同步失败", "error", err)
		return err
	}

	logger.Info("[YAML同步] 批量同步完成")

	// Also update rule templates for renamed nodes
	for _, update := range updates {
		if update.OldName != update.NewName {
			if err := syncNodeNameInTemplates(m.templatesDir, update.OldName, update.NewName); err != nil {
				logger.Info("[YAML同步] 模板同步失败", "node_name", update.OldName, "error", err)
			}
		}
	}

	return nil
}

// SyncNodeNameInTemplatesWithLock 只同步规则模板，使用内部锁，供外部订阅同步使用
// 外部订阅同步已经调用了 batchSyncNodesToYAMLFiles，这里只需要同步模板
func (m *YAMLSyncManager) SyncNodeNameInTemplatesWithLock(oldNodeName, newNodeName string) error {
	if oldNodeName == newNodeName {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return syncNodeNameInTemplates(m.templatesDir, oldNodeName, newNodeName)
}

// DeleteNodeFromTemplatesWithLock 只从规则模板删除节点，使用内部锁，供外部订阅同步使用
// 外部订阅同步已经调用了 deleteNodeFromYAMLFiles，这里只需要同步模板
func (m *YAMLSyncManager) DeleteNodeFromTemplatesWithLock(nodeName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return deleteNodeFromTemplates(m.templatesDir, nodeName)
}

// BatchSyncNodeNamesInTemplatesWithLock 批量同步规则模板中的节点名，使用内部锁
// 供外部订阅同步使用，只改模板，不改订阅 YAML
func (m *YAMLSyncManager) BatchSyncNodeNamesInTemplatesWithLock(updates []NodeUpdate) error {
	if len(updates) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, update := range updates {
		if update.OldName != update.NewName {
			if err := syncNodeNameInTemplates(m.templatesDir, update.OldName, update.NewName); err != nil {
				logger.Info("[YAML同步] 模板同步失败", "node_name", update.OldName, "error", err)
			}
		}
	}

	return nil
}
