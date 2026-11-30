package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"miaomiaowu/internal/auth"
	"miaomiaowu/internal/storage"
)

func newConfirmExternalSyncTestRepo(t *testing.T) *storage.TrafficRepository {
	t.Helper()
	repo, err := storage.NewTrafficRepository(filepath.Join(t.TempDir(), "confirm-external-sync.db"))
	if err != nil {
		t.Fatalf("NewTrafficRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

// stageConfirmExternalSyncSelection 模拟手动同步把候选节点放进待确认会话，返回会话 ID 和候选 ID。
func stageConfirmExternalSyncSelection(t *testing.T, username string, nodes []storage.Node) (string, []string) {
	t.Helper()
	candidates := make([]externalSyncCandidate, 0, len(nodes))
	for _, node := range nodes {
		candidates = append(candidates, externalSyncCandidate{
			SubscriptionName: "external-sub",
			Name:             node.NodeName,
			Protocol:         node.Protocol,
			node:             node,
		})
	}
	sessionID, err := storeExternalSyncSelection(username, candidates)
	if err != nil || sessionID == "" {
		t.Fatalf("store selection: id=%q err=%v", sessionID, err)
	}
	externalSyncSelections.Lock()
	session := externalSyncSelections.sessions[sessionID]
	ids := make([]string, 0, len(session.Candidates))
	for id := range session.Candidates {
		ids = append(ids, id)
	}
	externalSyncSelections.Unlock()
	return sessionID, ids
}

func newExternalSyncTestNodes(username string) []storage.Node {
	return []storage.Node{
		{
			Username:    username,
			NodeName:    "香港-01",
			Protocol:    "ss",
			Tag:         "良心云",
			ClashConfig: `{"name":"香港-01","type":"ss","server":"1.1.1.1","port":443,"cipher":"aes-128-gcm","password":"pass1"}`,
		},
		{
			Username:    username,
			NodeName:    "新加坡-01",
			Protocol:    "ss",
			Tag:         "良心云",
			ClashConfig: `{"name":"新加坡-01","type":"ss","server":"2.2.2.2","port":443,"cipher":"aes-128-gcm","password":"pass2"}`,
		},
	}
}

func callConfirmExternalSyncHandler(t *testing.T, h http.Handler, username, sessionID string, candidateIDs []string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(confirmExternalSyncRequest{SessionID: sessionID, CandidateIDs: candidateIDs})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/sync-external-subscriptions/confirm", bytes.NewReader(body))
	req = req.WithContext(auth.ContextWithUsername(req.Context(), username))
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	return recorder
}

// 确认保存新增节点后必须刷新绑定模板的订阅，否则模板订阅仍停留在不含这些新节点的旧内容。
func TestConfirmExternalSyncRefreshesTemplatesAfterSavingNodes(t *testing.T) {
	repo := newConfirmExternalSyncTestRepo(t)
	username := "confirm-refresh"
	nodes := newExternalSyncTestNodes(username)
	sessionID, candidateIDs := stageConfirmExternalSyncSelection(t, username, nodes)

	var refreshCalls int32
	var refreshUsername atomic.Value
	var refreshRepo atomic.Value
	h := newConfirmExternalSyncHandler(repo, func(gotRepo *storage.TrafficRepository, gotUsername string) {
		atomic.AddInt32(&refreshCalls, 1)
		refreshUsername.Store(gotUsername)
		refreshRepo.Store(gotRepo)
	})

	recorder := callConfirmExternalSyncHandler(t, h, username, sessionID, candidateIDs)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var resp struct {
		CreatedCount int `json:"created_count"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.CreatedCount != len(nodes) {
		t.Fatalf("created_count = %d, want %d", resp.CreatedCount, len(nodes))
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 1 {
		t.Fatalf("template refresh calls = %d, want 1", got)
	}
	if got, _ := refreshUsername.Load().(string); got != username {
		t.Fatalf("template refresh username = %q, want %q", got, username)
	}
	if got, _ := refreshRepo.Load().(*storage.TrafficRepository); got != repo {
		t.Fatalf("template refresh repo = %p, want %p", got, repo)
	}

	saved, err := repo.ListNodes(context.Background(), username)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(saved) != len(nodes) {
		t.Fatalf("saved nodes = %d, want %d", len(saved), len(nodes))
	}
}

// 没有选中任何新节点时不保存也不刷新，避免无意义地重写订阅文件。
func TestConfirmExternalSyncSkipsRefreshWithoutSelectedNodes(t *testing.T) {
	repo := newConfirmExternalSyncTestRepo(t)
	username := "confirm-no-selection"
	sessionID, _ := stageConfirmExternalSyncSelection(t, username, newExternalSyncTestNodes(username))

	var refreshCalls int32
	h := newConfirmExternalSyncHandler(repo, func(*storage.TrafficRepository, string) {
		atomic.AddInt32(&refreshCalls, 1)
	})

	recorder := callConfirmExternalSyncHandler(t, h, username, sessionID, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var resp struct {
		CreatedCount int `json:"created_count"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.CreatedCount != 0 {
		t.Fatalf("created_count = %d, want 0", resp.CreatedCount)
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 0 {
		t.Fatalf("template refresh calls = %d, want 0", got)
	}
	saved, err := repo.ListNodes(context.Background(), username)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(saved) != 0 {
		t.Fatalf("saved nodes = %d, want 0", len(saved))
	}
}

// 保存失败（节点没有入库）时不能刷新，否则会用旧节点重新生成订阅。
func TestConfirmExternalSyncDoesNotRefreshWhenSavingFails(t *testing.T) {
	username := "confirm-save-failure"
	sessionID, candidateIDs := stageConfirmExternalSyncSelection(t, username, newExternalSyncTestNodes(username))

	var refreshCalls int32
	// nil repo 会让 BatchCreateNodes 返回错误，模拟保存失败。
	h := newConfirmExternalSyncHandler(nil, func(*storage.TrafficRepository, string) {
		atomic.AddInt32(&refreshCalls, 1)
	})

	recorder := callConfirmExternalSyncHandler(t, h, username, sessionID, candidateIDs)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d, body = %s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 0 {
		t.Fatalf("template refresh calls = %d, want 0", got)
	}
}
