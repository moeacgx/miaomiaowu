package handler

import (
	"miaomiaowu/internal/logger"

	"gopkg.in/yaml.v3"
)

// patchEmptyProxyGroups 在 Clash 配置写出前,补丁所有空代理组(既没有 proxies 也没有 use/filter/include-all 的组)。
// 空组改成 proxies: [REJECT],记下组名并打日志。
// 返回修复后的配置和被补丁的组名列表。
func patchEmptyProxyGroups(data []byte) ([]byte, []string, error) {
	if len(data) == 0 {
		return data, nil, nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return data, nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return data, nil, nil
	}

	doc := root.Content[0]
	var groupsNode *yaml.Node
	for i := 0; i < len(doc.Content)-1; i += 2 {
		if doc.Content[i].Value == "proxy-groups" {
			groupsNode = doc.Content[i+1]
			break
		}
	}
	if groupsNode == nil || groupsNode.Kind != yaml.SequenceNode {
		return data, nil, nil
	}

	patchedGroups := []string{}
	for _, groupNode := range groupsNode.Content {
		if groupNode.Kind != yaml.MappingNode {
			continue
		}

		var groupName string
		hasProxies := false
		hasUse := false
		hasFilter := false
		hasIncludeAll := false

		for i := 0; i < len(groupNode.Content)-1; i += 2 {
			key := groupNode.Content[i].Value
			value := groupNode.Content[i+1]

			switch key {
			case "name":
				if value.Kind == yaml.ScalarNode {
					groupName = value.Value
				}
			case "proxies":
				if value.Kind == yaml.SequenceNode && len(value.Content) > 0 {
					hasProxies = true
				}
			case "use":
				if value.Kind == yaml.SequenceNode && len(value.Content) > 0 {
					hasUse = true
				}
			case "filter":
				if value.Kind == yaml.ScalarNode && value.Value != "" {
					hasFilter = true
				}
			case "include-all", "include-all-proxies", "include-all-providers":
				if value.Kind == yaml.ScalarNode && value.Value == "true" {
					hasIncludeAll = true
				} else if value.Kind == yaml.ScalarNode && value.Value != "false" && value.Value != "" {
					hasIncludeAll = true
				}
			}
		}

		// 判断是否为空组:没有 proxies、use、filter 或 include-all
		isEmpty := !hasProxies && !hasUse && !hasFilter && !hasIncludeAll
		if !isEmpty {
			continue
		}

		// 补丁:添加 proxies: [REJECT]
		rejectSeq := &yaml.Node{
			Kind: yaml.SequenceNode,
			Tag:  "!!seq",
		}
		rejectSeq.Content = append(rejectSeq.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Value: "REJECT",
		})

		// 查找是否已有 proxies key,如果有就更新,没有就追加
		foundProxiesKey := false
		for i := 0; i < len(groupNode.Content)-1; i += 2 {
			if groupNode.Content[i].Value == "proxies" {
				groupNode.Content[i+1] = rejectSeq
				foundProxiesKey = true
				break
			}
		}
		if !foundProxiesKey {
			groupNode.Content = append(groupNode.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: "proxies"},
				rejectSeq,
			)
		}

		patchedGroups = append(patchedGroups, groupName)
		logger.Info("[空代理组补丁] 补丁空代理组", "group_name", groupName)
	}

	if len(patchedGroups) == 0 {
		return data, nil, nil
	}

	out, err := MarshalYAMLWithIndent(&root)
	if err != nil {
		return data, patchedGroups, err
	}

	result := RemoveUnicodeEscapeQuotes(string(out))
	return []byte(result), patchedGroups, nil
}
