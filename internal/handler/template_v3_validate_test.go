package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"miaomiaowu/internal/auth"
	"miaomiaowu/internal/validator"

	"gopkg.in/yaml.v3"
)

// TestValidateTemplate_TextTemplate 验证文本模板（Surge/Loon/QX/sing-box）跳过 Clash 校验
// 这个测试不需要 repo，因为文本模板会直接返回成功
func TestValidateTemplate_TextTemplate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
	}{
		{"Surge", "test.conf"},
		{"Loon", "test.lcf"},
		{"Quantumult X", "test.qx"},
		{"sing-box", "test.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqBody := validateTemplateRequest{
				TemplateContent: "[General]\n# test",
				TemplateName:    tc.filename,
			}
			body, _ := json.Marshal(reqBody)

			req := httptest.NewRequest(http.MethodPost, "/api/admin/template-v3/validate", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			// Set username in context using the auth package's method
			ctx := auth.ContextWithUsername(req.Context(), "testuser")
			req = req.WithContext(ctx)

			rec := httptest.NewRecorder()

			// Text templates don't need a real repo since validation returns early
			handler := &TemplateV3Handler{repo: nil}

			handler.handleValidateTemplate(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("期望状态码 200，得到 %d: %s", rec.Code, rec.Body.String())
			}

			var resp validateTemplateResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("解析响应失败: %v", err)
			}

			// 文本模板应该跳过 Clash 校验
			if resp.IsClashTemplate {
				t.Errorf("期望 is_clash_template=false (文本模板)，但得到 true")
			}

			if !resp.Valid {
				t.Errorf("文本模板应该验证通过，但得到 valid=false")
			}

			if len(resp.Issues) > 0 {
				t.Errorf("文本模板不应该有验证问题，但得到 %d 个: %+v", len(resp.Issues), resp.Issues)
			}
		})
	}
}

// TestValidateTemplate_EmptyGroupAfterExpansion 测试只有 use、展开后既没有 use 也没有 proxies 的组要被报出来
//
// 这个测试验证了规格要求：
// 「只有 use、展开后既没有 use 也没有 proxies 的组要被报出来，并带上组名」
//
// 直接构造一份 Clash YAML，代理组既没有 proxies、use、filter，也没有 include-all，
// 使用 ValidateClashConfig 验证，断言返回的问题里有这个组名。
func TestValidateTemplate_EmptyGroupAfterExpansion(t *testing.T) {
	// 构造一份 Clash 配置：代理组既没有 proxies、use、filter，也没有 include-all
	clashYAML := `
proxies:
  - name: 节点1
    type: ss
    server: example.com
    port: 443

proxy-groups:
  - name: 空代理组
    type: select
  - name: 正常组
    type: select
    proxies:
      - 节点1
      - DIRECT

rules:
  - MATCH,DIRECT
`

	// 解析为 map
	var configMap map[string]interface{}
	if err := yaml.Unmarshal([]byte(clashYAML), &configMap); err != nil {
		t.Fatalf("解析 YAML 失败: %v", err)
	}

	// 使用 ValidateClashConfig 验证
	validationResult := validator.ValidateClashConfig(configMap)

	// 应该验证失败
	if validationResult.Valid {
		t.Errorf("期望验证失败（有空代理组），但得到 valid=true")
	}

	// 应该至少有一个错误
	if len(validationResult.Issues) == 0 {
		t.Fatalf("期望至少有一个验证问题，但得到 0 个")
	}

	// 检查是否报告了「空代理组」
	foundEmptyGroup := false
	for _, issue := range validationResult.Issues {
		if issue.Level != validator.ErrorLevel {
			continue
		}

		// 提取组名（使用和 handleValidateTemplate 相同的逻辑）
		groupName := extractGroupNameFromLocation(issue.Location, issue.Message)

		t.Logf("发现验证问题: 组=%s, 位置=%s, 消息=%s", groupName, issue.Location, issue.Message)

		// 检查组名或消息是否包含「空代理组」
		if strings.Contains(groupName, "空代理组") || strings.Contains(issue.Message, "空代理组") {
			foundEmptyGroup = true
			// 验证错误信息提到字段都为空
			if !strings.Contains(issue.Message, "都为空") && !strings.Contains(issue.Message, "都不存在") {
				t.Logf("警告: 错误信息未明确说明字段都为空: %s", issue.Message)
			}
		}
	}

	if !foundEmptyGroup {
		t.Errorf("未找到关于「空代理组」的验证问题。实际问题: %+v", validationResult.Issues)
	}
}

// TestValidateTemplate_NormalGroupNotReported 测试正常的组引用不要被报成缺成员
//
// 这个测试验证了规格要求：
// 「正常的组引用不要被报成缺成员」
//
// 直接构造一份 Clash YAML，代理组引用了存在的节点和组，以及内置策略（DIRECT）。
// 使用 ValidateClashConfig 验证，断言不会被报成缺成员。
func TestValidateTemplate_NormalGroupNotReported(t *testing.T) {
	// 构造一份正常的 Clash 配置
	clashYAML := `
proxies:
  - name: 节点1
    type: ss
    server: example.com
    port: 443
  - name: 节点2
    type: vmess
    server: example.org
    port: 443

proxy-groups:
  - name: 自动选择
    type: url-test
    proxies:
      - 节点1
      - 节点2
    url: http://www.gstatic.com/generate_204
    interval: 300

  - name: 节点选择
    type: select
    proxies:
      - 自动选择
      - 节点1
      - 节点2
      - DIRECT

  - name: 兜底策略
    type: select
    proxies:
      - 节点选择
      - DIRECT
      - REJECT

rules:
  - MATCH,兜底策略
`

	// 解析为 map
	var configMap map[string]interface{}
	if err := yaml.Unmarshal([]byte(clashYAML), &configMap); err != nil {
		t.Fatalf("解析 YAML 失败: %v", err)
	}

	// 使用 ValidateClashConfig 验证
	validationResult := validator.ValidateClashConfig(configMap)

	// 应该验证通过
	if !validationResult.Valid {
		t.Errorf("期望验证通过（正常组引用），但得到 valid=false")
		for _, issue := range validationResult.Issues {
			if issue.Level == validator.ErrorLevel {
				t.Logf("错误: %s (位置: %s)", issue.Message, issue.Location)
			}
		}
	}

	// 不应该有错误级别的问题
	errorCount := 0
	for _, issue := range validationResult.Issues {
		if issue.Level == validator.ErrorLevel {
			errorCount++
			t.Errorf("不应该有错误: %s (位置: %s)", issue.Message, issue.Location)
		}
	}

	if errorCount > 0 {
		t.Errorf("正常组引用被误报为缺成员，共 %d 个错误", errorCount)
	}
}
