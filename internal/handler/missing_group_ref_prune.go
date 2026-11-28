package handler

import (
	"miaomiaowu/internal/logger"

	"gopkg.in/yaml.v3"
)

// clashBuiltinProxyNames 是 Clash 内置的出站名,和 validator 里的 specialNodes 保持一致。
var clashBuiltinProxyNames = map[string]bool{
	"DIRECT":      true,
	"REJECT":      true,
	"REJECT-DROP": true,
	"PROXY":       true,
	"PASS":        true,
}

// removedGroupRefs 记录某个代理组被删掉的失效引用个数。
type removedGroupRefs struct {
	Group string
	Count int
}

// pruneMissingGroupRefs 是交给客户端前的最后一道清理:
// 删掉 proxy-groups[].proxies 里既不是顶层 proxies 节点、也不是代理组、也不是内置名的引用,
// 然后再跑一遍空组补丁(组因此变空时补成 proxies: [REJECT])。
// use 里是 proxy-providers 的名字,不在清理范围内。
// 返回清理后的配置、每个组被删的引用个数、被补丁的空组名。
func pruneMissingGroupRefs(data []byte) ([]byte, []removedGroupRefs, []string, error) {
	if len(data) == 0 {
		return data, nil, nil, nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return data, nil, nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return data, nil, nil, nil
	}

	doc := root.Content[0]
	var proxiesNode, groupsNode *yaml.Node
	for i := 0; i < len(doc.Content)-1; i += 2 {
		switch doc.Content[i].Value {
		case "proxies":
			proxiesNode = doc.Content[i+1]
		case "proxy-groups":
			groupsNode = doc.Content[i+1]
		}
	}
	if groupsNode == nil || groupsNode.Kind != yaml.SequenceNode {
		return data, nil, nil, nil
	}

	valid := make(map[string]bool, len(clashBuiltinProxyNames))
	for name := range clashBuiltinProxyNames {
		valid[name] = true
	}
	if proxiesNode != nil && proxiesNode.Kind == yaml.SequenceNode {
		for _, p := range proxiesNode.Content {
			if name, ok := groupRefScalar(p, "name"); ok {
				valid[name] = true
			}
		}
	}
	for _, g := range groupsNode.Content {
		if name, ok := groupRefScalar(g, "name"); ok {
			valid[name] = true
		}
	}

	var removed []removedGroupRefs
	for _, g := range groupsNode.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		groupName, _ := groupRefScalar(g, "name")
		for i := 0; i < len(g.Content)-1; i += 2 {
			if g.Content[i].Value != "proxies" {
				continue
			}
			seq := g.Content[i+1]
			if seq.Kind != yaml.SequenceNode {
				break
			}
			kept := make([]*yaml.Node, 0, len(seq.Content))
			dropped := 0
			for _, item := range seq.Content {
				// 只处理字符串名字,别名等其它写法原样保留
				if item.Kind == yaml.ScalarNode && !valid[item.Value] {
					dropped++
					continue
				}
				kept = append(kept, item)
			}
			if dropped > 0 {
				seq.Content = kept
				removed = append(removed, removedGroupRefs{Group: groupName, Count: dropped})
			}
			break
		}
	}

	if len(removed) == 0 {
		patched, patchedGroups, err := patchEmptyProxyGroups(data)
		return patched, nil, patchedGroups, err
	}

	out, err := MarshalYAMLWithIndent(&root)
	if err != nil {
		return data, removed, nil, err
	}
	cleaned := []byte(RemoveUnicodeEscapeQuotes(string(out)))

	patched, patchedGroups, err := patchEmptyProxyGroups(cleaned)
	if err != nil {
		return cleaned, removed, nil, err
	}
	return patched, removed, patchedGroups, nil
}

// groupRefScalar 读取映射节点里某个 key 对应的标量值。
func groupRefScalar(node *yaml.Node, key string) (string, bool) {
	if node == nil || node.Kind != yaml.MappingNode {
		return "", false
	}
	for i := 0; i < len(node.Content)-1; i += 2 {
		if node.Content[i].Value == key {
			v := node.Content[i+1]
			if v.Kind == yaml.ScalarNode {
				return v.Value, true
			}
			return "", false
		}
	}
	return "", false
}

// finalizeClientClashConfig 在 Clash 配置交给客户端前做最后清理,失败时原样返回。
// 日志只记组名和个数,不记订阅地址。
func finalizeClientClashConfig(logTag string, result string) string {
	out, removed, patchedGroups, err := pruneMissingGroupRefs([]byte(result))
	if err != nil {
		logger.Info(logTag+" 失效节点引用清理跳过", "error", err.Error())
		return result
	}
	for _, r := range removed {
		logger.Info(logTag+" 清理组内失效节点引用", "group_name", r.Group, "removed", r.Count)
	}
	if len(patchedGroups) > 0 {
		logger.Info(logTag+" 清理后空代理组补丁完成", "count", len(patchedGroups), "groups", patchedGroups)
	}
	return string(out)
}

// cleanseProxyGroupsBeforeWrite 在交付给客户端或写入磁盘前清洁代理组。
// 删掉 proxy-groups 里既不是顶层 proxies 节点、也不是代理组、也不是内置名的引用。
// use 里的集合名保留，删完后空组改成 proxies: [REJECT]。
// 返回清洁后的数据或清洁失败的错误。失败时不返回部分结果，要求调用者原样处理脏数据。
func cleanseProxyGroupsBeforeWrite(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return data, nil
	}

	out, _, _, err := pruneMissingGroupRefs(data)
	if err != nil {
		return nil, err
	}
	return out, nil
}
