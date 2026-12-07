package whitelist_routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/session_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/perms"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/session"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	config.Set(&config.Config{})
	perms.MustInitialize()

	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		panic(err)
	}

	code := m.Run()

	cleanup()
	os.Exit(code)
}

// newRouter 建立一个已登录为指定角色的路由，用于测试管理端行为。
func newRouter(t *testing.T, role perm_util.Role) http.Handler {
	t.Helper()

	gin.SetMode(gin.TestMode)

	user := models.User{
		Username:     fmt.Sprintf("admin_%d", time.Now().UnixNano()),
		PasswordHash: "x",
		Role:         role,
	}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		session.Manager.Set(c, session_util.KeyUserId, user.ID)
		c.Next()
	})
	Bind(router.Group("/lab-v1"))

	return session.Manager.LoadAndSave(router)
}

func do(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequest(method, path, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func decodeData(t *testing.T, w *httptest.ResponseRecorder, dest any) {
	t.Helper()

	var resp struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body.String())
	}
	if err := json.Unmarshal(resp.Data, dest); err != nil {
		t.Fatalf("解析 data 失败: %v, body=%s", err, w.Body.String())
	}
}

func TestWhitelistAdminAPI(t *testing.T) {
	if err := store.DB.Exec("DELETE FROM whitelist_entries").Error; err != nil {
		t.Fatalf("清理白名单失败: %v", err)
	}

	const (
		uuidZulu  = "11111111-1111-1111-1111-111111111111"
		uuidAlpha = "22222222-2222-2222-2222-222222222222"
		uuidGhost = "33333333-3333-3333-3333-333333333333"
	)

	handler := newRouter(t, perm_util.RoleOperator)

	// 游戏名不合法 → 400
	if w := do(t, handler, "POST", "/lab-v1/whitelist", map[string]any{"name": "bad name"}); w.Code != http.StatusBadRequest {
		t.Fatalf("非法名称返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 正常新增
	w := do(t, handler, "POST", "/lab-v1/whitelist", map[string]any{"name": "Zulu", "uuid": uuidZulu})
	if w.Code != http.StatusOK {
		t.Fatalf("新增返回 %d，body=%s", w.Code, w.Body.String())
	}
	var created struct {
		ID     uint   `json:"id"`
		UUID   string `json:"uuid"`
		Name   string `json:"name"`
		Active bool   `json:"active"`
	}
	decodeData(t, w, &created)
	if created.ID == 0 || created.UUID != uuidZulu || created.Name != "Zulu" || !created.Active {
		t.Fatalf("新增结果不符合预期: %+v", created)
	}

	// 同名 active、不同 UUID → 200：名称只是快照，身份只由 UUID 决定
	w = do(t, handler, "POST", "/lab-v1/whitelist", map[string]any{"name": "Zulu", "uuid": uuidAlpha})
	if w.Code != http.StatusOK {
		t.Fatalf("同名新增返回 %d，body=%s", w.Code, w.Body.String())
	}
	decodeData(t, w, &created)
	if created.UUID != uuidAlpha || created.Name != "Zulu" {
		t.Fatalf("同名新增结果不符合预期: %+v", created)
	}
	var sameName int64
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Where("name = ? AND active = ?", "Zulu", true).
		Count(&sameName).Error; err != nil {
		t.Fatalf("统计同名条目失败: %v", err)
	}
	if sameName != 2 {
		t.Fatalf("同名 active 条目数 = %d，期望 2", sameName)
	}

	// 第二个条目（保证停用操作不会撞上“最后一条”保护）
	if w = do(t, handler, "POST", "/lab-v1/whitelist", map[string]any{"name": "Alpha", "uuid": uuidAlpha}); w.Code != http.StatusOK {
		t.Fatalf("新增第二条返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 列表按名称排序，启用过滤生效
	w = do(t, handler, "GET", "/lab-v1/whitelist?active=true", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	var listed struct {
		Items []struct {
			UUID string `json:"uuid"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	decodeData(t, w, &listed)
	if listed.Total != 2 || len(listed.Items) != 2 {
		t.Fatalf("列表条数不符合预期: %+v", listed)
	}
	if listed.Items[0].UUID != uuidAlpha {
		t.Fatalf("列表应按名称排序，首项为 %s", listed.Items[0].UUID)
	}

	// 把 operator 用户绑定到 Zulu，停用后绑定应被清空
	if err := store.DB.Model(&models.User{}).
		Where("role = ?", perm_util.RoleOperator).
		Update("whitelist_uuid", uuidZulu).Error; err != nil {
		t.Fatalf("写绑定失败: %v", err)
	}

	if w = do(t, handler, "DELETE", "/lab-v1/whitelist/"+uuidZulu, nil); w.Code != http.StatusOK {
		t.Fatalf("停用返回 %d，body=%s", w.Code, w.Body.String())
	}

	var boundCount int64
	if err := store.DB.Model(&models.User{}).
		Where("whitelist_uuid = ?", uuidZulu).
		Count(&boundCount).Error; err != nil {
		t.Fatalf("统计绑定失败: %v", err)
	}
	if boundCount != 0 {
		t.Fatalf("停用后仍有 %d 个用户绑定该 UUID", boundCount)
	}

	// 未知 UUID → 404
	if w = do(t, handler, "DELETE", "/lab-v1/whitelist/"+uuidGhost, nil); w.Code != http.StatusNotFound {
		t.Fatalf("未知 UUID 返回 %d，body=%s", w.Code, w.Body.String())
	}

	// 最后一条也允许停用：原版 Java 服务器的 op 不受白名单限制，清空不会锁死服务器
	if w = do(t, handler, "DELETE", "/lab-v1/whitelist/"+uuidAlpha, nil); w.Code != http.StatusOK {
		t.Fatalf("停用最后一条返回 %d，body=%s", w.Code, w.Body.String())
	}

	w = do(t, handler, "GET", "/lab-v1/whitelist?active=true", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("列表返回 %d，body=%s", w.Code, w.Body.String())
	}
	decodeData(t, w, &listed)
	if listed.Total != 0 || len(listed.Items) != 0 {
		t.Fatalf("清空后仍有启用条目: %+v", listed)
	}

	// 基础角色无权限
	basicHandler := newRouter(t, perm_util.RoleBasic)
	if w = do(t, basicHandler, "GET", "/lab-v1/whitelist", nil); w.Code != http.StatusForbidden {
		t.Fatalf("基础角色返回 %d，body=%s", w.Code, w.Body.String())
	}
}
