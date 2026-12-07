package playerevents

import (
	"context"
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

const (
	uuidA = "11111111-1111-1111-1111-111111111111"
	uuidB = "22222222-2222-2222-2222-222222222222"
)

func resetTables(t *testing.T) {
	t.Helper()

	for _, table := range []string{"player_events", "whitelist_entries"} {
		if err := store.DB.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatalf("清理 %s 失败: %v", table, err)
		}
	}
}

func seedWhitelist(t *testing.T, uuid, name string) {
	t.Helper()

	entry := labmodels.WhitelistEntry{UUID: uuid, Name: name, Active: true}
	if err := store.DB.Create(&entry).Error; err != nil {
		t.Fatalf("写入白名单失败: %v", err)
	}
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

func countEvents(t *testing.T) int64 {
	t.Helper()

	var count int64
	if err := store.DB.Model(&labmodels.PlayerEvent{}).Count(&count).Error; err != nil {
		t.Fatalf("统计事件失败: %v", err)
	}
	return count
}

func at(second int) time.Time {
	return time.Date(2026, 12, 7, 12, 0, second, 0, time.UTC)
}

// 同一批乱序事件按最晚的 occurred_at 决定名称。
func TestRecordUsesLatestEventName(t *testing.T) {
	resetTables(t)
	seedWhitelist(t, uuidA, "OldName")

	accepted, err := Record(context.Background(), []Event{
		{UUID: uuidA, Name: "Newest", Type: EventTypeLogout, OccurredAt: at(30)},
		{UUID: uuidA, Name: "Older", Type: EventTypeLogin, OccurredAt: at(10)},
	})
	if err != nil {
		t.Fatalf("记录事件失败: %v", err)
	}
	if accepted != 2 {
		t.Fatalf("accepted = %d，期望 2", accepted)
	}
	if got := whitelistName(t, uuidA); got != "Newest" {
		t.Fatalf("白名单名称 = %q，期望 Newest", got)
	}
	if got := countEvents(t); got != 2 {
		t.Fatalf("事件行数 = %d，期望 2", got)
	}
}

// 非白名单 UUID 的事件仍要落库，但不新增白名单行。
func TestRecordKeepsUnknownUUIDOutOfWhitelist(t *testing.T) {
	resetTables(t)
	seedWhitelist(t, uuidA, "Alice")

	if _, err := Record(context.Background(), []Event{
		{UUID: uuidB, Name: "Stranger", Type: EventTypeLogin, OccurredAt: at(10)},
	}); err != nil {
		t.Fatalf("记录事件失败: %v", err)
	}

	if got := countEvents(t); got != 1 {
		t.Fatalf("事件行数 = %d，期望 1", got)
	}

	var count int64
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("统计白名单失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("白名单行数 = %d，期望 1", count)
	}
	if got := whitelistName(t, uuidA); got != "Alice" {
		t.Fatalf("白名单名称被意外修改为 %q", got)
	}
}

// 插件重试同一批事件时唯一键保证幂等。
func TestRecordIsIdempotent(t *testing.T) {
	resetTables(t)
	seedWhitelist(t, uuidA, "OldName")

	events := []Event{
		{UUID: uuidA, Name: "Renamed", Type: EventTypeLogin, OccurredAt: at(10)},
		{UUID: uuidA, Name: "Renamed", Type: EventTypeLogout, OccurredAt: at(20)},
	}

	for range 2 {
		if _, err := Record(context.Background(), events); err != nil {
			t.Fatalf("记录事件失败: %v", err)
		}
	}

	if got := countEvents(t); got != 2 {
		t.Fatalf("重复提交后事件行数 = %d，期望 2", got)
	}
	if got := whitelistName(t, uuidA); got != "Renamed" {
		t.Fatalf("白名单名称 = %q，期望 Renamed", got)
	}
}

// 重试旧批次不得把白名单名称回滚为更旧的值。
func TestRecordRetriedBatchDoesNotRevertName(t *testing.T) {
	resetTables(t)
	seedWhitelist(t, uuidA, "OldName")

	older := []Event{{UUID: uuidA, Name: "Older", Type: EventTypeLogin, OccurredAt: at(10)}}
	newer := []Event{{UUID: uuidA, Name: "Newer", Type: EventTypeLogout, OccurredAt: at(20)}}

	mustRecord(t, older)
	mustRecord(t, newer)
	mustRecord(t, older)

	if got := whitelistName(t, uuidA); got != "Newer" {
		t.Fatalf("重试旧批次后白名单名称 = %q，期望 Newer", got)
	}
	if got := countEvents(t); got != 2 {
		t.Fatalf("事件行数 = %d，期望 2", got)
	}
}

// 订阅者只收到新落库的事件；插件重试同一批不再播报。
func TestSubscribeReceivesFreshEventsOnly(t *testing.T) {
	resetTables(t)
	seedWhitelist(t, uuidA, "Alice")

	events, unsubscribe := Subscribe()
	defer unsubscribe()

	batch := []Event{
		{UUID: uuidA, Name: "Alice", Type: EventTypeLogin, OccurredAt: at(10)},
		{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: at(20)},
	}
	if _, err := Record(context.Background(), batch); err != nil {
		t.Fatalf("记录事件失败: %v", err)
	}

	for i := range batch {
		select {
		case event := <-events:
			if event.Type != batch[i].Type || !event.OccurredAt.Equal(batch[i].OccurredAt) {
				t.Fatalf("第 %d 个事件 = %+v，期望 %+v", i, event, batch[i])
			}
		case <-time.After(time.Second):
			t.Fatalf("等待第 %d 个事件超时", i)
		}
	}

	if _, err := Record(context.Background(), batch); err != nil {
		t.Fatalf("重复记录事件失败: %v", err)
	}

	select {
	case event := <-events:
		t.Fatalf("重复提交不应再广播事件: %+v", event)
	case <-time.After(100 * time.Millisecond):
	}
}
