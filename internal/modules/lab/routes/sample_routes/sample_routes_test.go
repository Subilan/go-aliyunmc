package sample_routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerevents"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		panic(err)
	}

	code := m.Run()

	cleanup()
	os.Exit(code)
}

type testEnvelope[T any] struct {
	Data    T      `json:"data"`
	Details string `json:"details"`
}

func callHandler[T any](t *testing.T, handler h.BasicHandler, query string) (int, testEnvelope[T]) {
	t.Helper()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)

	h.G(handler)(c)

	var envelope testEnvelope[T]
	if body := recorder.Body.Bytes(); len(body) > 0 {
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatalf("解析响应失败: %v，body=%s", err, body)
		}
	}
	return recorder.Code, envelope
}

func TestHandleGetPlayerCountHistoryValidatesParams(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	nowStr := now.Format(time.RFC3339)

	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"from 格式错误", "from=bad", 400},
		{"to 格式错误", "to=bad", 400},
		{"step 太小", "step=4", 400},
		{"step 不是整数", "step=abc", 400},
		{"step 太大", "step=90000", 400},
		{"from 晚于 to", "from=" + now.Add(time.Hour).Format(time.RFC3339) + "&to=" + nowStr, 400},
		{"超过 24 小时", "from=" + now.Add(-25*time.Hour).Format(time.RFC3339) + "&to=" + nowStr, 400},
		{"点数过多", "from=" + now.Add(-14*time.Hour).Format(time.RFC3339) + "&to=" + nowStr + "&step=5", 400},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, _ := callHandler[[]playerevents.CountPoint](t, HandleGetPlayerCountHistory, c.query)
			if status != c.want {
				t.Fatalf("状态码 = %d，期望 %d", status, c.want)
			}
		})
	}
}

func TestHandleGetPlayerCountHistoryGrid(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	query := "from=" + now.Add(-24*time.Hour).Format(time.RFC3339) + "&to=" + now.Format(time.RFC3339) + "&step=300"

	status, envelope := callHandler[[]playerevents.CountPoint](t, HandleGetPlayerCountHistory, query)
	if status != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（details=%s）", status, envelope.Details)
	}
	if len(envelope.Data) != 289 {
		t.Fatalf("点数 = %d，期望 289", len(envelope.Data))
	}
}

func TestHandleGetPlayerCountHistorySinglePoint(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	query := "from=" + now + "&to=" + now

	status, envelope := callHandler[[]playerevents.CountPoint](t, HandleGetPlayerCountHistory, query)
	if status != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（details=%s）", status, envelope.Details)
	}
	if len(envelope.Data) != 1 {
		t.Fatalf("点数 = %d，期望 1", len(envelope.Data))
	}
}

func TestHandleGetPlayerCountRealtimeHistory(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	if status, _ := callHandler[[]any](t, HandleGetPlayerCountRealtimeHistory, "from=bad"); status != 400 {
		t.Fatalf("from 格式错误状态码 = %d，期望 400", status)
	}
	if status, _ := callHandler[[]any](t, HandleGetPlayerCountRealtimeHistory,
		"from="+now.Add(time.Hour).Format(time.RFC3339)+"&to="+now.Format(time.RFC3339)); status != 400 {
		t.Fatalf("from 晚于 to 状态码 = %d，期望 400", status)
	}

	status, envelope := callHandler[[]any](t, HandleGetPlayerCountRealtimeHistory, "")
	if status != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（details=%s）", status, envelope.Details)
	}
	if envelope.Data == nil || len(envelope.Data) != 0 {
		t.Fatalf("监控未初始化时应返回空数组，得到 %#v", envelope.Data)
	}
}

// 只给 to 时按 [to-3h, to] 查询，而不是把 from 当成 now-3h 后 400。
func TestHandleGetPlayerCountHistoryToOnly(t *testing.T) {
	to := time.Now().UTC().Truncate(time.Second).Add(-5 * time.Hour)

	status, envelope := callHandler[[]playerevents.CountPoint](t, HandleGetPlayerCountHistory,
		"to="+to.Format(time.RFC3339)+"&step=300")
	if status != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（details=%s）", status, envelope.Details)
	}
	if len(envelope.Data) != 37 {
		t.Fatalf("点数 = %d，期望 37", len(envelope.Data))
	}
	if !envelope.Data[len(envelope.Data)-1].Time.Equal(to) {
		t.Fatalf("末点时间 = %v，期望 %v", envelope.Data[len(envelope.Data)-1].Time, to)
	}
}
