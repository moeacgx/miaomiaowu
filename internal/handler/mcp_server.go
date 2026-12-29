package handler

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"miaomiaowu/internal/auth"
	"miaomiaowu/internal/storage"
	"miaomiaowu/internal/version"
)

const mcpKeyStore = "mcp.keys.v1"

var mcpScopes = []string{"read", "template", "rule", "collection", "subscription_override", "refresh"}

type keyInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Scopes  []string  `json:"scopes"`
	Enabled bool      `json:"enabled"`
	Expires time.Time `json:"expires"`
}

type agentKey struct {
	keyInfo
	Owner        string
	OwnerCreated time.Time
	Digest       string
}

type mcpIdentity struct{}

type AgentMCP struct {
	repo      *storage.TrafficRepository
	transport http.Handler
	keysMu    sync.Mutex
	tools     map[string]agentTool
	writes    sync.Mutex
	receipts  map[string]string
	order     []string
}

type agentTool struct {
	Description string `json:"description"`
	Scope       string `json:"scope"`
	call        func(context.Context, json.RawMessage) (any, error)
}

func NewAgentMCP(repo *storage.TrafficRepository) *AgentMCP {
	h := &AgentMCP{repo: repo, tools: make(map[string]agentTool), receipts: make(map[string]string)}
	server := mcp.NewServer(&mcp.Implementation{Name: "miaomiaowu", Version: version.Version}, nil)
	h.register(server)
	h.transport = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return h
}

func mcpDigest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

// 预览绑定当前密钥、原始版本与待保存内容，避免误用另一份预览。
func previewProof(ctx context.Context, version, content string) string {
	key := ctx.Value(mcpIdentity{}).(agentKey)
	mac := hmac.New(sha256.New, []byte(key.Digest))
	mac.Write([]byte(version))
	mac.Write([]byte(content))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func (h *AgentMCP) keys(ctx context.Context) ([]agentKey, error) {
	value, err := h.repo.GetSystemSetting(ctx, mcpKeyStore)
	keys := []agentKey{}
	if err == nil && value != "" {
		err = json.Unmarshal([]byte(value), &keys)
	}
	return keys, err
}

func (h *AgentMCP) findKey(ctx context.Context, id, secret string) (agentKey, bool) {
	keys, err := h.keys(ctx)
	if err != nil {
		return agentKey{}, false
	}
	for _, key := range keys {
		if key.ID != id || !key.Enabled || !time.Now().Before(key.Expires) {
			continue
		}
		if secret == "" {
			if key.Owner != auth.UsernameFromContext(ctx) {
				continue
			}
		} else if subtle.ConstantTimeCompare([]byte(key.Digest), []byte(mcpDigest(secret))) != 1 {
			continue
		}
		user, err := h.repo.GetUser(ctx, key.Owner)
		if err == nil && user.IsActive && user.Role == storage.RoleAdmin && user.CreatedAt.Equal(key.OwnerCreated) {
			return key, true
		}
	}
	return agentKey{}, false
}

func (h *AgentMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// 仅供本地客户端通过 Bearer 接入，不接受网页跨站调用或登录令牌。
	if r.Header.Get("Origin") != "" {
		http.Error(w, "请使用 MCP 客户端连接", http.StatusForbidden)
		return
	}
	scheme, secret, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	id, part, ok := strings.Cut(secret, ".")
	if ok && part != "" && strings.EqualFold(scheme, "Bearer") {
		if key, found := h.findKey(r.Context(), id, secret); found {
			ctx := auth.ContextWithUsername(r.Context(), key.Owner)
			ctx = context.WithValue(ctx, mcpIdentity{}, key)
			r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
			h.transport.ServeHTTP(w, r.WithContext(ctx))
			return
		}
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="miaomiaowu"`)
	writeJSONError(w, 401, "调用密钥无效、已停用或过期")
}

// 管理界面与 MCP 共享工具实现。网页调试限定为当前管理员自己的密钥。
func (h *AgentMCP) Admin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	ctx := r.Context()
	owner := auth.UsernameFromContext(ctx)
	user, err := h.repo.GetUser(ctx, owner)
	if err != nil || !user.IsActive || user.Role != storage.RoleAdmin {
		writeJSONError(w, 403, "需要有效的管理员账号")
		return
	}
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/admin/mcp/") {
	case "GET keys":
		keys, err := h.keys(ctx)
		if err != nil {
			writeJSONError(w, 500, "读取密钥失败")
			return
		}
		list := []keyInfo{}
		for _, k := range keys {
			if k.Owner == owner && k.OwnerCreated.Equal(user.CreatedAt) {
				list = append(list, k.keyInfo)
			}
		}
		respondJSON(w, 200, map[string]any{"keys": list, "tools": h.tools, "scopes": mcpScopes})
	case "POST keys", "PUT keys", "DELETE keys":
		h.changeKey(w, r, user)
	case "GET calls":
		logs, err := h.repo.ListMCPCalls(ctx, owner)
		if err != nil {
			writeJSONError(w, 500, "读取调用记录失败")
			return
		}
		respondJSON(w, 200, logs)
	case "POST run":
		var req struct {
			ID   string
			Tool string
			Args json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			writeJSONError(w, 400, "调用参数无效")
			return
		}
		key, ok := h.findKey(ctx, req.ID, "")
		if !ok {
			writeJSONError(w, 403, "请选择已启用且有效的密钥")
			return
		}
		result, err := h.invoke(context.WithValue(ctx, mcpIdentity{}, key), req.Tool, req.Args)
		if err != nil {
			writeJSONError(w, 400, err.Error())
			return
		}
		respondJSON(w, 200, result)
	default:
		http.NotFound(w, r)
	}
}

func (h *AgentMCP) changeKey(w http.ResponseWriter, r *http.Request, user storage.User) {
	var in struct {
		ID, Name string
		Days     int
		Enabled  bool
		Scopes   []string
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		writeJSONError(w, 400, "密钥参数无效")
		return
	}
	h.keysMu.Lock()
	defer h.keysMu.Unlock()
	keys, err := h.keys(r.Context())
	if err != nil {
		writeJSONError(w, 500, "读取密钥失败")
		return
	}
	index := slices.IndexFunc(keys, func(k agentKey) bool {
		return k.ID == in.ID && k.Owner == user.Username && k.OwnerCreated.Equal(user.CreatedAt)
	})
	var secret string
	if r.Method == http.MethodPost {
		id := "mmw_" + rand.Text()
		secret = id + "." + rand.Text()
		index = len(keys)
		keys = append(keys, agentKey{Owner: user.Username, OwnerCreated: user.CreatedAt, Digest: mcpDigest(secret), keyInfo: keyInfo{ID: id}})
		in.Enabled = true
		if in.Scopes == nil {
			in.Scopes = mcpScopes
		}
		if in.Days == 0 {
			in.Days = 30
		}
	} else if index < 0 {
		writeJSONError(w, 404, "密钥不存在")
		return
	}
	if r.Method == http.MethodDelete {
		keys = slices.Delete(keys, index, index+1)
	} else {
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 128 || !slices.Contains(in.Scopes, "read") {
			writeJSONError(w, 400, "请填写名称并保留读取权限")
			return
		}
		for _, scope := range in.Scopes {
			if !slices.Contains(mcpScopes, scope) {
				writeJSONError(w, 400, "未知权限")
				return
			}
		}
		key := &keys[index]
		key.Name, key.Scopes, key.Enabled = in.Name, in.Scopes, in.Enabled
		if in.Days != 0 {
			if !slices.Contains([]int{7, 30, 90}, in.Days) {
				writeJSONError(w, 400, "有效期无效")
				return
			}
			key.Expires = time.Now().AddDate(0, 0, in.Days)
		}
	}
	data, err := json.Marshal(keys)
	if err != nil || h.repo.SetSystemSetting(r.Context(), mcpKeyStore, string(data)) != nil {
		writeJSONError(w, 500, "保存密钥失败")
		return
	}
	respondJSON(w, 200, map[string]string{"secret": secret})
}

// 用官方 SDK 生成输入约束，网页调试也经由同一权限检查和调用记录。
func addAgentTool[T any](h *AgentMCP, s *mcp.Server, name, desc, scope string, run func(context.Context, T) (any, error)) {
	h.tools[name] = agentTool{Description: desc, Scope: scope, call: func(ctx context.Context, raw json.RawMessage) (any, error) {
		var in T
		if json.Unmarshal(raw, &in) != nil {
			return nil, errors.New("工具参数格式错误")
		}
		return run(ctx, in)
	}}
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: desc, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: scope == "read"}}, func(ctx context.Context, _ *mcp.CallToolRequest, in T) (*mcp.CallToolResult, any, error) {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, nil, err
		}
		out, err := h.invoke(ctx, name, raw)
		return nil, out, err
	})
}

func (h *AgentMCP) invoke(ctx context.Context, name string, raw json.RawMessage) (out any, err error) {
	key, ok := ctx.Value(mcpIdentity{}).(agentKey)
	tool, found := h.tools[name]
	if !ok || !found {
		return nil, errors.New("未知工具或调用身份")
	}
	status := 200
	defer func() {
		if err != nil && status == 200 {
			status = 400
		}
		_ = h.repo.InsertOperationLog(context.WithoutCancel(ctx), storage.OperationLog{Actor: key.Owner, Method: "MCP", Path: key.Name + " · " + name, Status: status})
	}()
	if tool.Scope != "read" {
		h.writes.Lock()
		defer h.writes.Unlock()
		// 排队时密钥可能被停用或收回写权限。
		current, valid := h.findKey(ctx, key.ID, "")
		if !valid {
			status = 403
			return nil, errors.New("调用密钥已失效")
		}
		key = current
	}
	if !slices.Contains(key.Scopes, tool.Scope) {
		status = 403
		return nil, errors.New("密钥未授权此工具：" + tool.Scope)
	}
	if tool.Scope == "read" {
		return tool.call(ctx, raw)
	}
	var params struct {
		RequestID string `json:"request_id"`
	}
	if json.Unmarshal(raw, &params) != nil || strings.TrimSpace(params.RequestID) == "" || len(params.RequestID) > 128 {
		return nil, errors.New("写入必须提供唯一 request_id，重试时复用")
	}
	// 同一进程内串行检查版本，保留最近 256 次成功写入的回执，不缓存配置正文。
	id := key.ID + ":" + params.RequestID
	digest := mcpDigest(name + string(raw))
	if previous, exists := h.receipts[id]; exists {
		if previous != digest {
			return nil, errors.New("request_id 已用于其他操作")
		}
		return map[string]any{"ok": true, "replayed": true}, nil
	}
	out, err = tool.call(ctx, raw)
	if err == nil {
		if len(h.order) >= 256 {
			delete(h.receipts, h.order[0])
			h.order = h.order[1:]
		}
		h.order = append(h.order, id)
		h.receipts[id] = digest
	}
	return out, err
}
