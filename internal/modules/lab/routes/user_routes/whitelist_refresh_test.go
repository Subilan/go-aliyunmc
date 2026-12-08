package user_routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"
)

// stubResolvePlayerName 替换向 Mojang 查询当前名称的入口。
func stubResolvePlayerName(t *testing.T, fn func(context.Context, string) (string, error)) {
	t.Helper()

	original := resolvePlayerName
	resolvePlayerName = fn
	t.Cleanup(func() { resolvePlayerName = original })
}

// createWhitelistEntry 直接写入白名单行，避免测试依赖 Mojang。
func createWhitelistEntry(t *testing.T, uuid, name string) {
	t.Helper()

	entry := labmodels.WhitelistEntry{UUID: uuid, Name: name, Active: true}
	if err := store.DB.Create(&entry).Error; err != nil {
		t.Fatalf("添加白名单失败: %v", err)
	}
}

func refreshName(t *testing.T, handler http.Handler, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()

	req, err := http.NewRequest("POST", "/lab-v1/user/whitelist/refresh-name", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.AddCookie(cookie)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func whitelistName(t *testing.T, uuid string) string {
	t.Helper()

	var name string
	if err := store.DB.Raw("SELECT name FROM whitelist_entries WHERE uuid = ?", uuid).Scan(&name).Error; err != nil {
		t.Fatalf("读取白名单名称失败: %v", err)
	}
	return name
}

func TestHandleRefreshWhitelistNameRequiresBinding(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()
	user := createUserWithRole(t, fmt.Sprintf("refresh_unbound_%d", suffix), perm_util.RoleBasic)
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	if w := refreshName(t, handler, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("未绑定用户返回 %d，期望 403，body=%s", w.Code, w.Body.String())
	}
}

// 自助刷新只更新本人绑定的 UUID，其他白名单行保持不变。
func TestHandleRefreshWhitelistNameUpdatesOwnEntry(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	boundUUID := fmt.Sprintf("%08x-2222-4222-8222-%012x", suffix&0xffffffff, suffix&0xffffffffffff)
	otherUUID := fmt.Sprintf("%08x-3333-4333-8333-%012x", suffix&0xffffffff, suffix&0xffffffffffff)

	createWhitelistEntry(t, boundUUID, fmt.Sprintf("old%07d", suffix%10_000_000))
	createWhitelistEntry(t, otherUUID, fmt.Sprintf("oth%07d", suffix%10_000_000))
	otherName := whitelistName(t, otherUUID)

	user := createUserWithRole(t, fmt.Sprintf("refresh_bound_%d", suffix), perm_util.RoleBasic)
	user.WhitelistUUID = &boundUUID
	if err := store.DB.Save(user).Error; err != nil {
		t.Fatalf("绑定用户失败: %v", err)
	}
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	newName := fmt.Sprintf("new%07d", suffix%10_000_000)
	stubResolvePlayerName(t, func(_ context.Context, uuid string) (string, error) {
		if uuid != boundUUID {
			t.Fatalf("刷新请求了未绑定的 UUID: %s", uuid)
		}
		return newName, nil
	})

	w := refreshName(t, handler, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("刷新返回 %d，body=%s", w.Code, w.Body.String())
	}

	var resp struct {
		Data struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, w.Body.String())
	}
	if resp.Data.Name != newName {
		t.Fatalf("响应名称 = %q，期望 %q", resp.Data.Name, newName)
	}
	if got := whitelistName(t, boundUUID); got != newName {
		t.Fatalf("绑定行名称 = %q，期望 %q", got, newName)
	}
	if got := whitelistName(t, otherUUID); got != otherName {
		t.Fatalf("其他行名称被修改为 %q，期望 %q", got, otherName)
	}
}

func TestHandleRefreshWhitelistNamePlayerNotFound(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	boundUUID := fmt.Sprintf("%08x-4444-4444-8444-%012x", suffix&0xffffffff, suffix&0xffffffffffff)
	oldName := fmt.Sprintf("keep%07d", suffix%10_000_000)
	createWhitelistEntry(t, boundUUID, oldName)

	user := createUserWithRole(t, fmt.Sprintf("refresh_missing_%d", suffix), perm_util.RoleBasic)
	user.WhitelistUUID = &boundUUID
	if err := store.DB.Save(user).Error; err != nil {
		t.Fatalf("绑定用户失败: %v", err)
	}
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	stubResolvePlayerName(t, func(context.Context, string) (string, error) {
		return "", whitelist.ErrPlayerNotFound
	})

	if w := refreshName(t, handler, cookie); w.Code != http.StatusNotFound {
		t.Fatalf("玩家不存在返回 %d，期望 404，body=%s", w.Code, w.Body.String())
	}
	if got := whitelistName(t, boundUUID); got != oldName {
		t.Fatalf("失败时名称应保持不变，实际 %q", got)
	}

	var reloaded models.User
	if err := store.DB.First(&reloaded, user.ID).Error; err != nil {
		t.Fatalf("读取用户失败: %v", err)
	}
	if reloaded.WhitelistUUID == nil || *reloaded.WhitelistUUID != boundUUID {
		t.Fatalf("刷新失败不应改动绑定，实际 %v", reloaded.WhitelistUUID)
	}
}

// 只有在白名单中的绑定才会通过；停用后刷新按未在白名单中处理。
func TestHandleRefreshWhitelistNameInactiveEntry(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	boundUUID := fmt.Sprintf("%08x-5555-4555-8555-%012x", suffix&0xffffffff, suffix&0xffffffffffff)
	createWhitelistEntry(t, boundUUID, fmt.Sprintf("ina%07d", suffix%10_000_000))

	user := createUserWithRole(t, fmt.Sprintf("refresh_inactive_%d", suffix), perm_util.RoleBasic)
	user.WhitelistUUID = &boundUUID
	if err := store.DB.Save(user).Error; err != nil {
		t.Fatalf("绑定用户失败: %v", err)
	}
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	stubResolvePlayerName(t, func(context.Context, string) (string, error) {
		t.Fatal("停用条目不应请求 Mojang")
		return "", errors.New("unreachable")
	})

	// Deactivate 会清除绑定，因此这里直接改 active 保留绑定。
	if err := store.DB.Exec("UPDATE whitelist_entries SET active = 0 WHERE uuid = ?", boundUUID).Error; err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	if w := refreshName(t, handler, cookie); w.Code != http.StatusNotFound {
		t.Fatalf("停用条目返回 %d，期望 404，body=%s", w.Code, w.Body.String())
	}
}
