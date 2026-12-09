package user_routes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
)

func TestHandleGetProfileIncludesWhitelistName(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	gameName := fmt.Sprintf("profile%07d", suffix%10_000_000)
	boundUUID := fmt.Sprintf("%08x-6666-4666-8666-%012x", suffix&0xffffffff, suffix&0xffffffffffff)
	createWhitelistEntry(t, boundUUID, gameName)

	user := createUserWithRole(t, fmt.Sprintf("profile_name_%d", suffix), perm_util.RoleBasic)
	user.WhitelistUUID = &boundUUID
	if err := store.DB.Save(user).Error; err != nil {
		t.Fatalf("绑定用户失败: %v", err)
	}
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	req, err := http.NewRequest("GET", "/lab-v1/user/profile", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.AddCookie(cookie)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("获取个人资料返回 %d，body=%s", w.Code, w.Body.String())
	}

	var resp struct {
		Data struct {
			Username      string  `json:"username"`
			WhitelistUUID *string `json:"whitelist_uuid"`
			WhitelistName string  `json:"whitelist_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, w.Body.String())
	}
	if resp.Data.Username != user.Username {
		t.Fatalf("用户名 = %q，期望 %q", resp.Data.Username, user.Username)
	}
	if resp.Data.WhitelistUUID == nil || *resp.Data.WhitelistUUID != boundUUID {
		t.Fatalf("whitelist_uuid = %v，期望 %q", resp.Data.WhitelistUUID, boundUUID)
	}
	if resp.Data.WhitelistName != gameName {
		t.Fatalf("whitelist_name = %q，期望 %q", resp.Data.WhitelistName, gameName)
	}
}
