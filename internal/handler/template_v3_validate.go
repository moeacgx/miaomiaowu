package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/MMWOrg/mmwX-plugins/proxyparser/substore"
	"miaomiaowu/internal/auth"
	"miaomiaowu/internal/storage"
	"miaomiaowu/internal/validator"

	"gopkg.in/yaml.v3"
)

// validateTemplateRequest represents the request body for validating a template
type validateTemplateRequest struct {
	TemplateContent string `json:"template_content"` // Raw template content
	TemplateName    string `json:"template_name"`    // Template filename for type detection
}

// validateTemplateResponse represents the validation response
type validateTemplateResponse struct {
	IsClashTemplate bool                      `json:"is_clash_template"` // Whether Clash validation was performed
	Valid           bool                      `json:"valid"`             // Overall validation result
	Issues          []validationIssueResponse `json:"issues"`            // List of validation issues
	Message         string                    `json:"message"`           // Human-readable summary
}

// validationIssueResponse represents a single validation issue
type validationIssueResponse struct {
	GroupName string `json:"group_name"` // Name of the proxy group with the issue
	Reason    string `json:"reason"`     // Description of the issue
	Level     string `json:"level"`      // "error" or "warning"
}

// handleValidateTemplate validates a template by generating a full Clash config
// and checking for proxy group issues
func (h *TemplateV3Handler) handleValidateTemplate(w http.ResponseWriter, r *http.Request) {
	var req validateTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "无效的请求格式")
		return
	}

	if strings.TrimSpace(req.TemplateContent) == "" {
		writeJSONError(w, http.StatusBadRequest, "模板内容不能为空")
		return
	}

	templateName := strings.ToLower(strings.TrimSpace(req.TemplateName))

	// Check if this is a text template (Surge/Loon/QX/sing-box)
	// These don't use Clash proxy-groups format, so skip Clash validation
	isTextTemplate := strings.HasSuffix(templateName, ".conf") || // Surge
		strings.HasSuffix(templateName, ".lcf") || // Loon
		strings.HasSuffix(templateName, ".qx") || // Quantumult X
		strings.HasSuffix(templateName, ".json") // sing-box

	if isTextTemplate {
		// For text templates, return success without Clash validation
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(validateTemplateResponse{
			IsClashTemplate: false,
			Valid:           true,
			Issues:          []validationIssueResponse{},
			Message:         "文本模板已保存，未进行 Clash 配置校验",
		})
		return
	}

	result, err := h.validateClashTemplate(r.Context(), auth.UsernameFromContext(r.Context()), req.TemplateContent)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	respondJSON(w, http.StatusOK, result)
}

func (h *TemplateV3Handler) validateClashTemplate(ctx context.Context, username, content string) (*validateTemplateResponse, error) {
	nodes, err := h.repo.ListNodes(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("获取节点列表失败")
	}

	// 按用户配置的节点顺序排序
	if settings, err := h.repo.GetUserSettings(ctx, username); err == nil && len(settings.NodeOrder) > 0 {
		sortNodesByNodeOrder(nodes, settings.NodeOrder)
	}

	// Convert nodes to Clash format proxies
	var proxies []map[string]any
	nodeIDToName := make(map[int64]string, len(nodes))
	for _, node := range nodes {
		nodeIDToName[node.ID] = node.NodeName
	}

	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		var proxyConfig map[string]any
		if err := json.Unmarshal([]byte(node.ClashConfig), &proxyConfig); err != nil {
			continue
		}
		normalizeProxyFields(proxyConfig)
		if node.ChainProxyNodeID != nil {
			if targetName, ok := nodeIDToName[*node.ChainProxyNodeID]; ok {
				proxyConfig["dialer-proxy"] = targetName
			}
		}
		proxies = append(proxies, proxyConfig)
	}

	// Get proxy provider configs for template processing
	providerConfigsSlice, err := h.repo.ListProxyProviderConfigs(ctx, username)
	if err != nil {
		// Not critical, continue without providers
		providerConfigsSlice = nil
	}

	// Convert to pointer slice for compatibility
	var providerConfigs []*storage.ProxyProviderConfig
	for i := range providerConfigsSlice {
		providerConfigs = append(providerConfigs, &providerConfigsSlice[i])
	}

	// Build providers map (tag -> node names) for template processing
	providers := make(map[string][]string)
	if len(providerConfigs) > 0 {
		providerTagSet := make(map[string]bool)
		for _, config := range providerConfigs {
			providerTagSet[config.Name] = true
		}
		for _, node := range nodes {
			if !node.Enabled {
				continue
			}
			for _, t := range node.Tags {
				if providerTagSet[t] {
					providers[t] = append(providers[t], node.NodeName)
				}
			}
		}
	}

	// Generate the full subscription config using the same path as actual subscription generation
	result, err := h.generateAndValidateClashConfig(ctx, username, content, proxies, nodes, providers, providerConfigs)
	if err != nil {
		return nil, fmt.Errorf("生成订阅配置失败: %w", err)
	}
	return result, nil
}

// generateAndValidateClashConfig generates a full Clash config and validates proxy groups
func (h *TemplateV3Handler) generateAndValidateClashConfig(
	ctx context.Context,
	username string,
	templateContent string,
	proxies []map[string]any,
	nodes []storage.Node,
	providers map[string][]string,
	providerConfigs []*storage.ProxyProviderConfig,
) (*validateTemplateResponse, error) {
	// Use the same processing as actual subscription generation
	processor := substore.NewTemplateV3Processor(nil, providers)

	// Prepare template with provider snapshots
	prepared, providerPlan := prepareTemplateProviderSnapshots(ctx, h.repo, username, templateContent, nodes, providers)

	// Process the template
	processed, err := processor.ProcessTemplate(prepared, proxies)
	if err != nil {
		return nil, fmt.Errorf("处理模板失败: %w", err)
	}

	// Inject proxies
	processed, err = injectProxiesIntoTemplate(processed, proxies)
	if err != nil {
		return nil, fmt.Errorf("注入节点失败: %w", err)
	}

	// Finish provider snapshots (convert to []storage.ProxyProviderConfig)
	var configs []storage.ProxyProviderConfig
	if providerConfigs != nil {
		for _, pc := range providerConfigs {
			if pc != nil {
				configs = append(configs, *pc)
			}
		}
	}
	processed = finishTemplateProviderSnapshots(processed, providerPlan, configs)

	// Parse the generated config as YAML
	var configMap map[string]interface{}
	if err := yaml.Unmarshal([]byte(processed), &configMap); err != nil {
		return nil, fmt.Errorf("解析生成的配置失败: %w", err)
	}

	// Validate using the same validator as subscription files
	validationResult := validator.ValidateClashConfig(configMap)

	// Convert validation issues to response format
	var issues []validationIssueResponse
	for _, issue := range validationResult.Issues {
		if issue.Level == validator.ErrorLevel {
			// Extract group name from location if available
			groupName := extractGroupNameFromLocation(issue.Location, issue.Message)
			issues = append(issues, validationIssueResponse{
				GroupName: groupName,
				Reason:    issue.Message,
				Level:     "error",
			})
		}
	}

	// Generate message
	var message string
	if validationResult.Valid {
		message = "✅ 模板校验通过"
	} else {
		message = fmt.Sprintf("❌ 发现 %d 个配置错误", len(issues))
	}

	return &validateTemplateResponse{
		IsClashTemplate: true,
		Valid:           validationResult.Valid,
		Issues:          issues,
		Message:         message,
	}, nil
}

// extractGroupNameFromLocation extracts the proxy group name from the validation location or message
func extractGroupNameFromLocation(location, message string) string {
	// Try to extract from location like "proxy-groups[2]" and match with message
	// If message contains the group name in quotes, extract it
	if idx := strings.Index(message, "代理组 \""); idx >= 0 {
		start := idx + len("代理组 \"")
		if end := strings.Index(message[start:], "\""); end >= 0 {
			return message[start : start+end]
		}
	}

	// Fallback: return the location as-is
	if location != "" {
		return location
	}

	return "未知"
}
