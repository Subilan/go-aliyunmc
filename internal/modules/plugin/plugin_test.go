package plugin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
)

const testToken = "0123456789abcdef0123456789abcdef"

func TestMain(m *testing.M) {
	config.Set(&config.Config{})

	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		panic(err)
	}

	code := m.Run()

	cleanup()
	os.Exit(code)
}

func newTestRouter(t *testing.T, cfg config.Plugin) http.Handler {
	t.Helper()

	config.Set(&config.Config{Plugin: cfg})
	MustInitialize()
	t.Cleanup(func() {
		if globalRuntime != nil {
			globalRuntime.limiter.Stop()
			globalRuntime = nil
		}
	})

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Bind(engine)
	return engine
}

func resetWhitelist(t *testing.T) {
	t.Helper()

	if err := store.DB.Exec("DELETE FROM whitelist_entries").Error; err != nil {
		t.Fatalf("清理白名单失败: %v", err)
	}
}

func seedWhitelist(t *testing.T, uuid, name string, active bool) {
	t.Helper()

	// GORM 对带 default:true 的 bool 字段会把 false 当作零值并写入默认值，
	// 因此先创建再用显式更新落成停用状态。
	entry := labmodels.WhitelistEntry{UUID: uuid, Name: name, Active: true}
	if err := store.DB.Create(&entry).Error; err != nil {
		t.Fatalf("写入白名单失败: %v", err)
	}
	if !active {
		if err := store.DB.Model(&entry).Update("active", false).Error; err != nil {
			t.Fatalf("停用白名单失败: %v", err)
		}
	}
}

func do(t *testing.T, handler http.Handler, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, Prefix+"/whitelist", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestWhitelistRequiresBearerToken(t *testing.T) {
	resetWhitelist(t)
	seedWhitelist(t, "11111111-1111-1111-1111-111111111111", "Alice", true)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})

	for _, tc := range []struct {
		name   string
		header string
	}{
		{"missing", ""},
		{"wrong scheme", "Basic " + testToken},
		{"empty token", "Bearer "},
		{"wrong token", "Bearer " + strings.Repeat("f", 32)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{}
			if tc.header != "" {
				headers["Authorization"] = tc.header
			}

			recorder := do(t, handler, headers)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("状态码 = %d，期望 401，body=%s", recorder.Code, recorder.Body.String())
			}
			if recorder.Header().Get("WWW-Authenticate") == "" {
				t.Error("401 响应缺少 WWW-Authenticate")
			}
		})
	}

	recorder := do(t, handler, map[string]string{"Authorization": "Bearer " + testToken})
	if recorder.Code != http.StatusOK {
		t.Fatalf("正确 token 应当通过，得到 %d，body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestWhitelistReturnsOnlyActiveEntries(t *testing.T) {
	resetWhitelist(t)
	seedWhitelist(t, "11111111-1111-1111-1111-111111111111", "Bravo", true)
	seedWhitelist(t, "22222222-2222-2222-2222-222222222222", "Alpha", true)
	seedWhitelist(t, "33333333-3333-3333-3333-333333333333", "Inactive", false)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})
	recorder := do(t, handler, map[string]string{"Authorization": "Bearer " + testToken})
	if recorder.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，body=%s", recorder.Code, recorder.Body.String())
	}

	var resp struct {
		Data struct {
			Entries []whitelist.Entry `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, recorder.Body.String())
	}

	got := resp.Data.Entries
	if len(got) != 2 {
		t.Fatalf("条目数 = %d，期望 2：%+v", len(got), got)
	}
	if got[0].Name != "Alpha" || got[1].Name != "Bravo" {
		t.Fatalf("条目未按名称排序: %+v", got)
	}
	if got[0].UUID != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("UUID = %q", got[0].UUID)
	}

	if cacheControl := recorder.Header().Get("Cache-Control"); cacheControl != "no-store" {
		t.Errorf("Cache-Control = %q，期望 no-store", cacheControl)
	}
	if vary := recorder.Header().Get("Vary"); vary != "Authorization" {
		t.Errorf("Vary = %q，期望 Authorization", vary)
	}
	if etag := recorder.Header().Get("ETag"); !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Errorf("ETag = %q，期望带引号", etag)
	}
}

func TestWhitelistETagNotModified(t *testing.T) {
	resetWhitelist(t)
	seedWhitelist(t, "11111111-1111-1111-1111-111111111111", "Alice", true)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	first := do(t, handler, auth)
	if first.Code != http.StatusOK {
		t.Fatalf("首次请求状态码 = %d，body=%s", first.Code, first.Body.String())
	}
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("首次响应缺少 ETag")
	}

	second := do(t, handler, map[string]string{
		"Authorization": "Bearer " + testToken,
		"If-None-Match": etag,
	})
	if second.Code != http.StatusNotModified {
		t.Fatalf("未变化时状态码 = %d，期望 304，body=%s", second.Code, second.Body.String())
	}
	if second.Body.Len() != 0 {
		t.Fatalf("304 响应不应带 body: %s", second.Body.String())
	}

	weak := do(t, handler, map[string]string{
		"Authorization": "Bearer " + testToken,
		"If-None-Match": "W/" + etag,
	})
	if weak.Code != http.StatusNotModified {
		t.Fatalf("弱校验未变化时状态码 = %d，期望 304", weak.Code)
	}

	seedWhitelist(t, "22222222-2222-2222-2222-222222222222", "Bob", true)

	changed := do(t, handler, map[string]string{
		"Authorization": "Bearer " + testToken,
		"If-None-Match": etag,
	})
	if changed.Code != http.StatusOK {
		t.Fatalf("名单变化后状态码 = %d，期望 200，body=%s", changed.Code, changed.Body.String())
	}
	if newETag := changed.Header().Get("ETag"); newETag == etag {
		t.Fatal("名单变化后 ETag 不应保持不变")
	}
}

func TestWhitelistEmptyReturnsArray(t *testing.T) {
	resetWhitelist(t)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})
	recorder := do(t, handler, map[string]string{"Authorization": "Bearer " + testToken})
	if recorder.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，body=%s", recorder.Code, recorder.Body.String())
	}

	var resp struct {
		Data struct {
			Entries []whitelist.Entry `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, recorder.Body.String())
	}
	if resp.Data.Entries == nil {
		t.Fatalf("空名单应返回 [] 而不是 null: %s", recorder.Body.String())
	}
	if len(resp.Data.Entries) != 0 {
		t.Fatalf("空名单返回了 %d 条: %+v", len(resp.Data.Entries), resp.Data.Entries)
	}
}

func TestWhitelistDisabledIsNotRegistered(t *testing.T) {
	handler := newTestRouter(t, config.Plugin{Enabled: false, Token: testToken})

	recorder := do(t, handler, map[string]string{"Authorization": "Bearer " + testToken})
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("未启用时状态码 = %d，期望 404", recorder.Code)
	}
}

func TestWhitelistRateLimit(t *testing.T) {
	resetWhitelist(t)

	handler := newTestRouter(t, config.Plugin{
		Enabled:            true,
		Token:              testToken,
		RateLimitPerMinute: 1,
	})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	if first := do(t, handler, auth); first.Code != http.StatusOK {
		t.Fatalf("第一次请求状态码 = %d，body=%s", first.Code, first.Body.String())
	}
	if second := do(t, handler, auth); second.Code != http.StatusTooManyRequests {
		t.Fatalf("第二次请求状态码 = %d，期望 429", second.Code)
	}
}
