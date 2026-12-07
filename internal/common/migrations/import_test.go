package migrations_test

import (
	"os"
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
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

const playerEventsImportPath = "manual/player_events_import_20261207.sql"

var expectedEventsPerUUID = map[string]int64{
	"ec2727f1-2a71-4db8-9807-75b4ce2ea01f": 192,
	"8bdfbbd2-f4da-41b7-8d79-964211e21d97": 168,
	"5c94fc15-3e60-447a-b642-431e8815f41d": 36,
	"1d3e9233-1cae-45c4-950f-531837fa1ca5": 20,
	"2da21d0b-6ea9-44e1-b70a-1f233818d63b": 10,
	"f275f045-e4f8-4b2e-8f5f-a83f507a98f1": 4,
	"dd9dc794-cfcd-42d5-98c5-477eaa857e8f": 4,
	"3dae263f-be6f-4386-87ae-d2a0be5f9148": 4,
}

func runPlayerEventsImport(t *testing.T) {
	t.Helper()

	data, err := os.ReadFile(playerEventsImportPath)
	if err != nil {
		t.Fatalf("读取导入 SQL 失败: %v", err)
	}
	if err := store.DB.Exec(string(data)).Error; err != nil {
		t.Fatalf("执行导入 SQL 失败: %v", err)
	}
}

func TestPlayerEventsImport(t *testing.T) {
	if err := store.DB.Exec("DELETE FROM player_events").Error; err != nil {
		t.Fatalf("清理事件失败: %v", err)
	}

	runPlayerEventsImport(t)
	runPlayerEventsImport(t) // 幂等

	var total int64
	if err := store.DB.Model(&labmodels.PlayerEvent{}).Count(&total).Error; err != nil {
		t.Fatalf("统计事件失败: %v", err)
	}
	if total != 438 {
		t.Fatalf("事件总数 = %d，期望 438", total)
	}

	for uuid, want := range expectedEventsPerUUID {
		var count int64
		if err := store.DB.Model(&labmodels.PlayerEvent{}).Where("uuid = ?", uuid).Count(&count).Error; err != nil {
			t.Fatalf("统计 %s 失败: %v", uuid, err)
		}
		if count != want {
			t.Fatalf("%s 事件数 = %d，期望 %d", uuid, count, want)
		}
	}

	// 每个 UUID 的事件必须 login/logout 交替且闭合，会话时长 < 24 小时。
	rows, err := store.DB.Model(&labmodels.PlayerEvent{}).
		Select("uuid", "event_type", "occurred_at").
		Order("uuid, occurred_at, id").
		Rows()
	if err != nil {
		t.Fatalf("读取事件失败: %v", err)
	}
	defer rows.Close()

	byUUID := make(map[string][]labmodels.PlayerEvent)
	for rows.Next() {
		var event labmodels.PlayerEvent
		if err := rows.Scan(&event.UUID, &event.EventType, &event.OccurredAt); err != nil {
			t.Fatalf("扫描事件失败: %v", err)
		}
		byUUID[event.UUID] = append(byUUID[event.UUID], event)
	}

	for uuid, events := range byUUID {
		expectLogin := true
		var loginAt time.Time
		for _, event := range events {
			if expectLogin {
				if event.EventType != "login" {
					t.Fatalf("%s 在 %v 期待 login，得到 %s", uuid, event.OccurredAt, event.EventType)
				}
				loginAt = event.OccurredAt
			} else {
				if event.EventType != "logout" {
					t.Fatalf("%s 在 %v 期待 logout，得到 %s", uuid, event.OccurredAt, event.EventType)
				}
				if d := event.OccurredAt.Sub(loginAt); d <= 0 || d >= 24*time.Hour {
					t.Fatalf("%s 的会话时长不合理: %v", uuid, d)
				}
			}
			expectLogin = !expectLogin
		}
		if !expectLogin {
			t.Fatalf("%s 存在未闭合的 login", uuid)
		}
	}
}
