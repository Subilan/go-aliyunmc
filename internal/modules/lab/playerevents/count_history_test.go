package playerevents

import (
	"context"
	"testing"
	"time"
)

// 11:59 的 login 计入基线，窗口内 logout 与 login 逐点结算。
func TestCountHistoryAppliesEventsOnGrid(t *testing.T) {
	resetTables(t)

	mustRecord(t, []Event{
		{UUID: uuidA, Name: "Alice", Type: EventTypeLogin, OccurredAt: at(-60)},
		{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: at(5)},
		{UUID: uuidB, Name: "Bob", Type: EventTypeLogin, OccurredAt: at(10)},
	})

	points, err := CountHistory(context.Background(), at(0), at(10), 5*time.Second)
	if err != nil {
		t.Fatalf("推断人数历史失败: %v", err)
	}

	want := []CountPoint{
		{Time: at(0), Count: 1},
		{Time: at(5), Count: 0},
		{Time: at(10), Count: 1},
	}
	if len(points) != len(want) {
		t.Fatalf("点数 = %d，期望 %d", len(points), len(want))
	}
	for i := range want {
		if !points[i].Time.Equal(want[i].Time) {
			t.Fatalf("第 %d 点时间 = %v，期望 %v", i, points[i].Time, want[i].Time)
		}
		if points[i].Count != want[i].Count {
			t.Fatalf("第 %d 点人数 = %d，期望 %d", i, points[i].Count, want[i].Count)
		}
	}
}

func TestCountHistorySinglePoint(t *testing.T) {
	resetTables(t)

	points, err := CountHistory(context.Background(), at(0), at(0), 5*time.Second)
	if err != nil {
		t.Fatalf("推断人数历史失败: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("点数 = %d，期望 1", len(points))
	}
	if points[0].Count != 0 {
		t.Fatalf("人数 = %d，期望 0", points[0].Count)
	}
}

// 没有 login 的 logout 不应该把人数压到负数。
func TestCountHistoryClampsAtZero(t *testing.T) {
	resetTables(t)

	mustRecord(t, []Event{
		{UUID: uuidA, Name: "Alice", Type: EventTypeLogout, OccurredAt: at(0)},
	})

	points, err := CountHistory(context.Background(), at(0), at(5), 5*time.Second)
	if err != nil {
		t.Fatalf("推断人数历史失败: %v", err)
	}
	for _, point := range points {
		if point.Count != 0 {
			t.Fatalf("人数 = %d，期望 0", point.Count)
		}
	}
}

func TestCountHistoryRejectsInvalidRange(t *testing.T) {
	resetTables(t)

	if points, err := CountHistory(context.Background(), at(10), at(0), 5*time.Second); err != nil || len(points) != 0 {
		t.Fatalf("反向区间应返回空切片，得到 %v (err=%v)", points, err)
	}
	if points, err := CountHistory(context.Background(), at(0), at(10), 0); err != nil || len(points) != 0 {
		t.Fatalf("非法 step 应返回空切片，得到 %v (err=%v)", points, err)
	}
}

func mustRecord(t *testing.T, events []Event) {
	t.Helper()

	if _, err := Record(context.Background(), events); err != nil {
		t.Fatalf("记录事件失败: %v", err)
	}
}
