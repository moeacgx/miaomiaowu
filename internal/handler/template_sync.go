package handler

import (
	"fmt"
	"miaomiaowu/internal/logger"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// syncNodeNameInTemplates updates node name references in rule template files
// when a node is renamed. Only updates exact matches in proxy-groups' proxies arrays.
// Does not modify use, filter, exclude-filter, proxy-provider-snapshots, or special markers.
func syncNodeNameInTemplates(templatesDir, oldName, newName string) error {
	if templatesDir == "" || oldName == "" || newName == "" {
		return nil
	}

	entries, err := os.ReadDir(templatesDir)
	if err != nil {
		return fmt.Errorf("read templates directory: %w", err)
	}

	modifiedCount := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		filename := entry.Name()
		ext := strings.ToLower(filepath.Ext(filename))
		// Only process Clash YAML templates
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		if filename == ".keep.yaml" {
			continue
		}

		filePath := filepath.Join(templatesDir, filename)
		modified, err := updateNodeNameInTemplate(filePath, oldName, newName)
		if err != nil {
			logger.Info("[模板同步] 更新模板失败", "filename", filename, "error", err)
			continue
		}
		if modified {
			modifiedCount++
			logger.Info("[模板同步] 已更新模板中的节点名", "filename", filename, "old_name", oldName, "new_name", newName)
		}
	}

	if modifiedCount > 0 {
		logger.Info("[模板同步] 节点改名已同步到规则模板", "old_name", oldName, "new_name", newName, "modified_count", modifiedCount)
	}
	return nil
}

// deleteNodeFromTemplates removes node name references from rule template files
// when a node is deleted. Only removes exact matches from proxy-groups' proxies arrays.
func deleteNodeFromTemplates(templatesDir, nodeName string) error {
	if templatesDir == "" || nodeName == "" {
		return nil
	}

	entries, err := os.ReadDir(templatesDir)
	if err != nil {
		return fmt.Errorf("read templates directory: %w", err)
	}

	modifiedCount := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		filename := entry.Name()
		ext := strings.ToLower(filepath.Ext(filename))
		// Only process Clash YAML templates
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		if filename == ".keep.yaml" {
			continue
		}

		filePath := filepath.Join(templatesDir, filename)
		modified, err := deleteNodeFromTemplate(filePath, nodeName)
		if err != nil {
			logger.Info("[模板同步] 删除模板节点失败", "filename", filename, "error", err)
			continue
		}
		if modified {
			modifiedCount++
			logger.Info("[模板同步] 已从模板删除节点", "filename", filename, "node_name", nodeName)
		}
	}

	if modifiedCount > 0 {
		logger.Info("[模板同步] 节点删除已同步到规则模板", "node_name", nodeName, "modified_count", modifiedCount)
	}
	return nil
}

// updateNodeNameInTemplate updates a single template file, renaming oldName to newName
// in proxy-groups' proxies arrays. Returns true if the file was modified.
func updateNodeNameInTemplate(filePath, oldName, newName string) (bool, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}

	var rootNode yaml.Node
	if err := yaml.Unmarshal(data, &rootNode); err != nil {
		return false, err
	}

	modified := false
	if rootNode.Kind == yaml.DocumentNode && len(rootNode.Content) > 0 {
		docNode := rootNode.Content[0]
		if docNode.Kind == yaml.MappingNode {
			for i := 0; i < len(docNode.Content); i += 2 {
				if i+1 >= len(docNode.Content) {
					break
				}
				keyNode := docNode.Content[i]
				if keyNode.Value == "proxy-groups" {
					valueNode := docNode.Content[i+1]
					if renameNodeInProxyGroupsArray(valueNode, oldName, newName) {
						modified = true
					}
					break
				}
			}
		}
	}

	if !modified {
		return false, nil
	}

	output, err := MarshalYAMLWithIndent(&rootNode)
	if err != nil {
		return false, err
	}

	fixed := RemoveUnicodeEscapeQuotes(string(output))
	return true, os.WriteFile(filePath, []byte(fixed), 0644)
}

// deleteNodeFromTemplate removes nodeName from a single template file's
// proxy-groups' proxies arrays. Returns true if the file was modified.
func deleteNodeFromTemplate(filePath, nodeName string) (bool, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}

	var rootNode yaml.Node
	if err := yaml.Unmarshal(data, &rootNode); err != nil {
		return false, err
	}

	modified := false
	if rootNode.Kind == yaml.DocumentNode && len(rootNode.Content) > 0 {
		docNode := rootNode.Content[0]
		if docNode.Kind == yaml.MappingNode {
			for i := 0; i < len(docNode.Content); i += 2 {
				if i+1 >= len(docNode.Content) {
					break
				}
				keyNode := docNode.Content[i]
				if keyNode.Value == "proxy-groups" {
					valueNode := docNode.Content[i+1]
					if removeNodeFromProxyGroupsArray(valueNode, nodeName) {
						modified = true
					}
					break
				}
			}
		}
	}

	if !modified {
		return false, nil
	}

	output, err := MarshalYAMLWithIndent(&rootNode)
	if err != nil {
		return false, err
	}

	fixed := RemoveUnicodeEscapeQuotes(string(output))
	return true, os.WriteFile(filePath, []byte(fixed), 0644)
}

// renameNodeInProxyGroupsArray renames oldName to newName in all proxy-groups' proxies arrays.
// Only modifies exact string matches in proxies arrays. Does not modify special markers or built-in outbound.
// Returns true if any change was made.
func renameNodeInProxyGroupsArray(groupsNode *yaml.Node, oldName, newName string) bool {
	if groupsNode == nil || groupsNode.Kind != yaml.SequenceNode {
		return false
	}

	// Don't rename special markers or built-in outbound
	if isSpecialMarkerOrOutbound(oldName) {
		return false
	}

	modified := false
	for _, groupNode := range groupsNode.Content {
		if groupNode.Kind != yaml.MappingNode {
			continue
		}

		for i := 0; i < len(groupNode.Content); i += 2 {
			if i+1 >= len(groupNode.Content) {
				break
			}
			keyNode := groupNode.Content[i]
			if keyNode.Value == "proxies" {
				valueNode := groupNode.Content[i+1]
				if valueNode.Kind == yaml.SequenceNode {
					for _, proxyNode := range valueNode.Content {
						if proxyNode.Kind == yaml.ScalarNode && proxyNode.Value == oldName {
							proxyNode.Value = newName
							modified = true
						}
					}
				}
				break
			}
		}
	}
	return modified
}

// isSpecialMarkerOrOutbound checks if a name is a special marker or built-in outbound
// that should not be modified during template sync
func isSpecialMarkerOrOutbound(name string) bool {
	// Template markers
	if strings.HasPrefix(name, "__") && strings.HasSuffix(name, "__") {
		return true
	}
	// Built-in outbound
	switch name {
	case "DIRECT", "REJECT", "REJECT-DROP":
		return true
	}
	return false
}

// removeNodeFromProxyGroupsArray removes nodeName from all proxy-groups' proxies arrays.
// Only removes exact string matches. Does not remove special markers or built-in outbound.
// Returns true if any change was made.
func removeNodeFromProxyGroupsArray(groupsNode *yaml.Node, nodeName string) bool {
	if groupsNode == nil || groupsNode.Kind != yaml.SequenceNode {
		return false
	}

	// Don't remove special markers or built-in outbound
	if isSpecialMarkerOrOutbound(nodeName) {
		return false
	}

	modified := false
	for _, groupNode := range groupsNode.Content {
		if groupNode.Kind != yaml.MappingNode {
			continue
		}

		for i := 0; i < len(groupNode.Content); i += 2 {
			if i+1 >= len(groupNode.Content) {
				break
			}
			keyNode := groupNode.Content[i]
			if keyNode.Value == "proxies" {
				valueNode := groupNode.Content[i+1]
				if valueNode.Kind == yaml.SequenceNode {
					newContent := make([]*yaml.Node, 0, len(valueNode.Content))
					for _, proxyNode := range valueNode.Content {
						if proxyNode.Kind == yaml.ScalarNode && proxyNode.Value == nodeName {
							modified = true
							continue
						}
						newContent = append(newContent, proxyNode)
					}
					valueNode.Content = newContent
				}
				break
			}
		}
	}
	return modified
}
