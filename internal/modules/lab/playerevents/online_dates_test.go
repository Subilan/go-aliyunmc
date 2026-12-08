package playerevents

import (
	"testing"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/timezone"
)

func localAt(day, hour int) time.Time {
	return time.Date(2026, 12, day, hour, 0, 0, 0, timezone.Location)
}

func seedEvents(t *testing.T, uuid, name string, events ...Event) {
	t.Helper()

	for i := range events {
		events[i].UUID = uuid
		events[i].Name = name
	}
	mustRecord(t, events)
}

func days(dates []time.Time) []int {
	result := make([]int, 0, len(dates))
	for _, date := range dates {
		result = append(result, date.Day())
	}
	return result
}

func assertDays(t *testing.T, got []time.Time, want ...int) {
	t.Helper()

	gotDays := days(got)
	if len(gotDays) != len(want) {
		t.Fatalf("日期 = %v，期望 %v", gotDays, want)
	}
	for i := range want {
		if gotDays[i] != want[i] {
			t.Fatalf("日期 = %v，期望 %v", gotDays, want)
		}
	}
}

// 会话覆盖 login 到 logout 之间的每一天。
func TestOnlineDatesCoversSession(t *testing.T) {
	resetTables(t)
	seedEvents(t, uuidA, "Alice",
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogin, OccurredAt: localAt(1, 10)},
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: localAt(3, 9)},
	)

	assertDays(t, OnlineDates(uuidA), 1, 2, 3)
}

// 没有 logout 的会话：允许跨一天；跨两天以上兜底到 login 次日末尾。
func TestOnlineDatesUnclosedSessionTolerance(t *testing.T) {
	login := localAt(1, 10)
	rows := []playerEventRow{{EventType: EventTypeLogin, OccurredAt: login}}

	cases := []struct {
		name string
		now  time.Time
		want []int
	}{
		{"同一天", localAt(1, 20), []int{1}},
		{"跨一天", localAt(2, 8), []int{1, 2}},
		{"跨两天", localAt(3, 12), []int{1, 2}},
		{"跨多天", localAt(10, 12), []int{1, 2}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertDays(t, datesFromEventsAt(rows, c.now), c.want...)
		})
	}
}

// 没有 login 的 logout 计入 logout 当天。
func TestOnlineDatesLogoutWithoutLogin(t *testing.T) {
	resetTables(t)
	seedEvents(t, uuidA, "Alice",
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: localAt(2, 12)},
	)

	assertDays(t, OnlineDates(uuidA), 2)
}

// 即使事件使用 UTC 表示，在线日期也必须按业务时区切日。
func TestOnlineDatesUsesBusinessZone(t *testing.T) {
	rows := []playerEventRow{{
		EventType:  EventTypeLogin,
		OccurredAt: time.Date(2026, 12, 1, 16, 30, 0, 0, time.UTC),
	}}
	now := time.Date(2026, 12, 2, 1, 0, 0, 0, timezone.Location)

	assertDays(t, datesFromEventsAt(rows, now), 2)
}

func TestBatchOnlineDates(t *testing.T) {
	resetTables(t)
	seedEvents(t, uuidA, "Alice",
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogin, OccurredAt: localAt(1, 10)},
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: localAt(3, 9)},
	)
	seedEvents(t, uuidB, "Bob",
		Event{UUID: uuidB, Name: "Bob", Type: EventTypeLogin, OccurredAt: localAt(2, 10)},
	)

	result, err := BatchOnlineDates([]string{uuidA, uuidB, "not-a-uuid"})
	if err != nil {
		t.Fatalf("批量查询失败: %v", err)
	}
	assertDays(t, result[uuidA], 1, 2, 3)
	// Bob 的 login 没有 logout：按「允许跨一天」计入次日。
	assertDays(t, result[uuidB], 2, 3)
	if _, ok := result["not-a-uuid"]; ok {
		t.Fatal("非法 UUID 不应出现在结果中")
	}
}

func TestJoinStreakAndLastSeen(t *testing.T) {
	resetTables(t)
	seedEvents(t, uuidA, "Alice",
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogin, OccurredAt: localAt(1, 10)},
		Event{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: localAt(3, 9)},
	)

	if got := JoinStreak(uuidA); got != 3 {
		t.Fatalf("连续在线天数 = %d，期望 3", got)
	}

	lastSeen := LastSeen(uuidA)
	if lastSeen == nil {
		t.Fatal("最近在线时间不应为 nil")
	}
	if !lastSeen.Equal(localAt(3, 9)) {
		t.Fatalf("最近在线时间 = %v，期望 %v", lastSeen, localAt(3, 9))
	}

	if got := LastSeen(uuidB); got != nil {
		t.Fatalf("没有事件时应返回 nil，得到 %v", got)
	}
	if got := JoinStreak(uuidB); got != 0 {
		t.Fatalf("没有事件时连续天数 = %d，期望 0", got)
	}
	if got := OnlineDates("not-a-uuid"); len(got) != 0 {
		t.Fatalf("非法 UUID 应返回空，得到 %v", got)
	}
}
