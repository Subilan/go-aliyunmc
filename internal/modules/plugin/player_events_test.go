package plugin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
)

const (
	playerUUID = "11111111-1111-1111-1111-111111111111"
	otherUUID  = "22222222-2222-2222-2222-222222222222"
)

func resetPlayerEvents(t *testing.T) {
	t.Helper()

	if err := store.DB.Exec("DELETE FROM player_events").Error; err != nil {
		t.Fatalf("清理玩家事件失败: %v", err)
	}
}

func countPlayerEvents(t *testing.T) int64 {
	t.Helper()

	var count int64
	if err := store.DB.Model(&labmodels.PlayerEvent{}).Count(&count).Error; err != nil {
		t.Fatalf("统计玩家事件失败: %v", err)
	}
	return count
}

func whitelistName(t *testing.T, uuid string) string {
	t.Helper()

	var name string
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Where("uuid = ?", uuid).
		Pluck("name", &name).Error; err != nil {
		t.Fatalf("读取白名单名称失败: %v", err)
	}
	return name
}

func postEvents(t *testing.T, handler http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, Prefix+"/player-events", strings.NewReader(body))
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	return string(data)
}

func TestPlayerEventsRequiresBearerToken(t *testing.T) {
	resetPlayerEvents(t)
	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})

	body := mustJSON(t, map[string]any{"events": []map[string]any{{
		"uuid":        playerUUID,
		"name":        "Alice",
		"type":        "login",
		"occurred_at": "2026-12-07T12:00:00.123Z",
	}}})

	if recorder := postEvents(t, handler, "", body); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("缺少 token 时状态码 = %d，期望 401，body=%s", recorder.Code, recorder.Body.String())
	}
	if got := countPlayerEvents(t); got != 0 {
		t.Fatalf("未认证请求不应写库，事件行数 = %d", got)
	}
}

func TestPlayerEventsRecordsAndRefreshesName(t *testing.T) {
	resetPlayerEvents(t)
	resetWhitelist(t)
	seedWhitelist(t, playerUUID, "OldName", true)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})
	body := mustJSON(t, map[string]any{"events": []map[string]any{
		{
			"uuid":        playerUUID,
			"name":        "OldName",
			"type":        "login",
			"occurred_at": "2026-12-07T12:00:00Z",
		},
		{
			"uuid":        playerUUID,
			"name":        "NewName",
			"type":        "logout",
			"occurred_at": "2026-12-07T12:30:00.123456Z",
		},
	}})

	recorder := postEvents(t, handler, testToken, body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，body=%s", recorder.Code, recorder.Body.String())
	}

	var resp struct {
		Data struct {
			Accepted int `json:"accepted"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v，body=%s", err, recorder.Body.String())
	}
	if resp.Data.Accepted != 2 {
		t.Fatalf("accepted = %d，期望 2", resp.Data.Accepted)
	}

	if got := countPlayerEvents(t); got != 2 {
		t.Fatalf("事件行数 = %d，期望 2", got)
	}
	if got := whitelistName(t, playerUUID); got != "NewName" {
		t.Fatalf("白名单名称 = %q，期望 NewName", got)
	}

	// 毫秒截断后落库，字段值可核对。
	var event labmodels.PlayerEvent
	if err := store.DB.Where("event_type = ?", "logout").Take(&event).Error; err != nil {
		t.Fatalf("读取事件失败: %v", err)
	}
	if event.UUID != playerUUID || event.Name != "NewName" {
		t.Fatalf("事件内容不符合预期: %+v", event)
	}
	if event.OccurredAt.Nanosecond()%int(1e6) != 0 {
		t.Fatalf("occurred_at 未截断到毫秒: %v", event.OccurredAt)
	}

	// 插件重试同一批事件：仍返回 200，事件行数不变。
	if again := postEvents(t, handler, testToken, body); again.Code != http.StatusOK {
		t.Fatalf("重复提交状态码 = %d，body=%s", again.Code, again.Body.String())
	}
	if got := countPlayerEvents(t); got != 2 {
		t.Fatalf("重复提交后事件行数 = %d，期望 2", got)
	}
}

func TestPlayerEventsRejectsInvalidBatches(t *testing.T) {
	resetPlayerEvents(t)
	resetWhitelist(t)
	seedWhitelist(t, playerUUID, "OldName", true)

	handler := newTestRouter(t, config.Plugin{Enabled: true, Token: testToken})

	tooMany := make([]map[string]any, 0, 101)
	for range 101 {
		tooMany = append(tooMany, map[string]any{
			"uuid":        playerUUID,
			"name":        "Alice",
			"type":        "login",
			"occurred_at": "2026-12-07T12:00:00Z",
		})
	}

	cases := map[string]string{
		"empty":    mustJSON(t, map[string]any{"events": []any{}}),
		"too many": mustJSON(t, map[string]any{"events": tooMany}),
		"uuid": mustJSON(t, map[string]any{"events": []map[string]any{{
			"uuid":        "not-a-uuid",
			"name":        "Alice",
			"type":        "login",
			"occurred_at": "2026-12-07T12:00:00Z",
		}}}),
		"name": mustJSON(t, map[string]any{"events": []map[string]any{{
			"uuid":        playerUUID,
			"name":        "bad name",
			"type":        "login",
			"occurred_at": "2026-12-07T12:00:00Z",
		}}}),
		"type": mustJSON(t, map[string]any{"events": []map[string]any{{
			"uuid":        playerUUID,
			"name":        "Alice",
			"type":        "join",
			"occurred_at": "2026-12-07T12:00:00Z",
		}}}),
		"occurred_at": mustJSON(t, map[string]any{"events": []map[string]any{{
			"uuid": playerUUID,
			"name": "Alice",
			"type": "login",
		}}}),
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := postEvents(t, handler, testToken, body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("状态码 = %d，期望 400，body=%s", recorder.Code, recorder.Body.String())
			}
			if got := countPlayerEvents(t); got != 0 {
				t.Fatalf("非法批次不应写库，事件行数 = %d", got)
			}
			if got := whitelistName(t, playerUUID); got != "OldName" {
				t.Fatalf("非法批次不应修改白名单名称，实际 %q", got)
			}
		})
	}
}
