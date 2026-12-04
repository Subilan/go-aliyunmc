package user_routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	forummodels "github.com/Subilan/go-aliyunmc/internal/modules/forum/models"
)

func TestForumAccount(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()
	user := createUserWithRole(t, fmt.Sprintf("forumacct%d", suffix), perm_util.RoleBasic)
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	do := func(method, body string) (*httptest.ResponseRecorder, ForumAccount) {
		t.Helper()
		var req *http.Request
		if body == "" {
			req, _ = http.NewRequest(method, "/lab-v1/user/forum-account", nil)
		} else {
			req, _ = http.NewRequest(method, "/lab-v1/user/forum-account", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
		}
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		var response struct {
			Data ForumAccount `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatalf("failed to parse response: %v, body=%s", err, w.Body.String())
		}
		return w, response.Data
	}

	// 没有 forum_profiles 行时视为尚未开通，且 GET 不会创建资料行。
	w, account := do("GET", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d, body=%s", http.StatusOK, w.Code, w.Body.String())
	}
	if account.HasAccount {
		t.Fatalf("expected has_account false, got %+v", account)
	}
	if account.Nickname != nil {
		t.Fatalf("expected nickname nil, got %q", *account.Nickname)
	}
	if account.JoinedAt != nil {
		t.Fatalf("expected joined_at nil, got %v", *account.JoinedAt)
	}
	var count int64
	if err := store.DB.Model(&forummodels.Profile{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
		t.Fatalf("failed to count forum profiles: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no forum profile after GET, got %d", count)
	}

	// 尚未开通时不允许修改昵称。
	if resp, _ := do("PATCH", `{"nickname":"Tide"}`); resp.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d, body=%s", http.StatusForbidden, resp.Code, resp.Body.String())
	}

	// 首次论坛登录会创建 forum_profiles，这里直接插入等效记录。
	profile := forummodels.Profile{UserID: user.ID, AvatarShape: forummodels.AvatarShapeCircle}
	if err := store.DB.Create(&profile).Error; err != nil {
		t.Fatalf("failed to create forum profile: %v", err)
	}

	w, account = do("GET", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d, body=%s", http.StatusOK, w.Code, w.Body.String())
	}
	if !account.HasAccount || account.Nickname != nil {
		t.Fatalf("expected opened account without nickname, got %+v", account)
	}
	var created forummodels.Profile
	if err := store.DB.Where("user_id = ?", user.ID).First(&created).Error; err != nil {
		t.Fatalf("failed to reload forum profile: %v", err)
	}
	if account.JoinedAt == nil || !account.JoinedAt.Equal(created.CreatedAt) {
		t.Fatalf("expected joined_at %v, got %v", created.CreatedAt, account.JoinedAt)
	}

	// 昵称会被 trim 后保存，返回值取自数据库。
	w, account = do("PATCH", `{"nickname":"  Tide  "}`)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d, body=%s", http.StatusOK, w.Code, w.Body.String())
	}
	if !account.HasAccount || account.Nickname == nil || *account.Nickname != "Tide" {
		t.Fatalf("expected nickname Tide, got %+v", account)
	}

	var stored forummodels.Profile
	if err := store.DB.Where("user_id = ?", user.ID).First(&stored).Error; err != nil {
		t.Fatalf("failed to reload forum profile: %v", err)
	}
	if stored.Nickname == nil || *stored.Nickname != "Tide" {
		t.Fatalf("expected stored nickname Tide, got %v", stored.Nickname)
	}

	// 显式传 null 清空昵称。
	w, account = do("PATCH", `{"nickname":null}`)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d, body=%s", http.StatusOK, w.Code, w.Body.String())
	}
	if !account.HasAccount || account.Nickname != nil {
		t.Fatalf("expected cleared nickname, got %+v", account)
	}

	// 校验失败统一返回 400，文案来自论坛侧的昵称规范化。
	invalidCases := []struct {
		name string
		body string
	}{
		{name: "missing field", body: `{}`},
		{name: "too long", body: `{"nickname":"` + strings.Repeat("a", 33) + `"}`},
		{name: "control char", body: "{\"nickname\":\"Ti\\u0001de\"}"},
		{name: "wrong type", body: `{"nickname":42}`},
	}
	for _, c := range invalidCases {
		if resp, _ := do("PATCH", c.body); resp.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected status %d, got %d, body=%s", c.name, http.StatusBadRequest, resp.Code, resp.Body.String())
		}
	}
}
