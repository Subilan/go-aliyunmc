package user_routes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"
)

// stubResolvePlayerUUID 替换绑定时的 Mojang 解析，避免测试依赖外部网络。
func stubResolvePlayerUUID(t *testing.T, fn func(context.Context, string) (string, string, error)) {
	t.Helper()

	original := resolvePlayerUUID
	resolvePlayerUUID = fn
	t.Cleanup(func() { resolvePlayerUUID = original })
}

// 绑定先由名称解析出 UUID，再按 UUID 查表：表里的旧名称不影响绑定。
func TestHandleBindWhitelistResolvesUUID(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	staleName := fmt.Sprintf("s%08d", suffix%100_000_000)
	newName := fmt.Sprintf("n%08d", suffix%100_000_000)
	ghostName := fmt.Sprintf("g%08d", suffix%100_000_000)
	gameUUID := fmt.Sprintf(
		"%08x-0000-4000-8000-%012x", suffix&0xffffffff, suffix&0xffffffffffff,
	)
	absentUUID := fmt.Sprintf(
		"%08x-1111-4111-8111-%012x", suffix&0xffffffff, suffix&0xffffffffffff,
	)

	if _, err := whitelist.Add(context.Background(), staleName, &gameUUID); err != nil {
		t.Fatalf("添加白名单失败: %v", err)
	}

	stubResolvePlayerUUID(t, func(_ context.Context, name string) (string, string, error) {
		switch name {
		case newName:
			return gameUUID, newName, nil
		case ghostName:
			return absentUUID, ghostName, nil
		default:
			return "", "", whitelist.ErrPlayerNotFound
		}
	})

	user := createUserWithRole(t, fmt.Sprintf("bind_%d", suffix), perm_util.RoleBasic)
	cookie := loginAndGetSessionCookie(t, handler, user.Username, "password123")

	bind := func(name string) *httptest.ResponseRecorder {
		body, err := json.Marshal(bindWhitelistRequest{Name: name})
		if err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
		req, err := http.NewRequest("POST", "/lab-v1/user/whitelist/bind", bytes.NewBuffer(body))
		if err != nil {
			t.Fatalf("构造请求失败: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	if w := bind(newName); w.Code != http.StatusOK {
		t.Fatalf("绑定返回 %d，body=%s", w.Code, w.Body.String())
	}

	var bound models.User
	if err := store.DB.Where("id = ?", user.ID).Take(&bound).Error; err != nil {
		t.Fatalf("读取用户失败: %v", err)
	}
	if bound.WhitelistUUID == nil || *bound.WhitelistUUID != gameUUID {
		t.Fatalf("whitelist_uuid = %v，期望 %s", bound.WhitelistUUID, gameUUID)
	}

	var stored struct {
		Name string
	}
	if err := store.DB.Raw("SELECT name FROM whitelist_entries WHERE uuid = ?", gameUUID).Scan(&stored).Error; err != nil {
		t.Fatalf("读取白名单失败: %v", err)
	}
	if stored.Name != staleName {
		t.Fatalf("绑定不应改写白名单名称，实际 %q，期望 %q", stored.Name, staleName)
	}

	// 解析出的 UUID 不在白名单中。
	if w := bind(ghostName); w.Code != http.StatusNotFound {
		t.Fatalf("不在白名单中的玩家返回 %d，body=%s", w.Code, w.Body.String())
	}

	// Mojang 查不到该玩家。
	if w := bind("NoSuchPlayer"); w.Code != http.StatusNotFound {
		t.Fatalf("未知玩家返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 名称格式不合法，不调用 Mojang。
	if w := bind("bad name"); w.Code != http.StatusBadRequest {
		t.Fatalf("非法名称返回 %d，body=%s", w.Code, w.Body.String())
	}
}
