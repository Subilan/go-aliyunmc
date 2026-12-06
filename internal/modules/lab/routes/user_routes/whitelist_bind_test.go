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

// 绑定读取的是数据库白名单表，不再是缓存文件。
func TestHandleBindWhitelistReadsDatabase(t *testing.T) {
	handler := setupTestRouter()
	suffix := time.Now().UnixNano()

	gameName := fmt.Sprintf("b%08d", suffix%100_000_000)
	gameUUID := fmt.Sprintf(
		"%08x-0000-4000-8000-%012x", suffix&0xffffffff, suffix&0xffffffffffff,
	)
	if _, err := whitelist.Add(context.Background(), gameName, &gameUUID); err != nil {
		t.Fatalf("添加白名单失败: %v", err)
	}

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

	if w := bind(gameName); w.Code != http.StatusOK {
		t.Fatalf("绑定返回 %d，body=%s", w.Code, w.Body.String())
	}

	var bound models.User
	if err := store.DB.Where("id = ?", user.ID).Take(&bound).Error; err != nil {
		t.Fatalf("读取用户失败: %v", err)
	}
	if bound.WhitelistUUID == nil || *bound.WhitelistUUID != gameUUID {
		t.Fatalf("whitelist_uuid = %v, want %s", bound.WhitelistUUID, gameUUID)
	}

	if w := bind("NoSuchPlayer"); w.Code != http.StatusNotFound {
		t.Fatalf("未在白名单中的名称返回 %d，body=%s", w.Code, w.Body.String())
	}
}
