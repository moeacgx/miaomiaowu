package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"miaomiaowu/internal/auth"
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

// 完整的集成测试需要真实的数据库连接,这里只测试文本模板的分流逻辑
// 更详细的验证测试可以在集成测试中进行，或者需要建立完整的 mock 基础设施
