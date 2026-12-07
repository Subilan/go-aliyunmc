package monitors

import (
	"testing"
	"time"
)

func TestPlayerCountHistorySnapshotRange(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := newPlayerCountHistory()
	for i := range 3 {
		h.Append(t0.Add(time.Duration(i)*5*time.Second), int64(i+1))
	}

	all := h.SnapshotRange(time.Time{}, time.Time{})
	if len(all) != 3 {
		t.Fatalf("全量点数 = %d，期望 3", len(all))
	}
	for i, point := range all {
		if !point.Time.Equal(t0.Add(time.Duration(i) * 5 * time.Second)) {
			t.Fatalf("第 %d 点时间 = %v，期望 %v", i, point.Time, t0.Add(time.Duration(i)*5*time.Second))
		}
		if point.Count != uint8(i+1) {
			t.Fatalf("第 %d 点人数 = %d，期望 %d", i, point.Count, i+1)
		}
	}

	if got := h.SnapshotRange(t0.Add(5*time.Second), time.Time{}); len(got) != 2 {
		t.Fatalf("下界过滤后点数 = %d，期望 2", len(got))
	}
	if got := h.SnapshotRange(time.Time{}, t0.Add(5*time.Second)); len(got) != 2 {
		t.Fatalf("上界过滤后点数 = %d，期望 2", len(got))
	}
	if got := h.SnapshotRange(t0.Add(5*time.Second), t0.Add(5*time.Second)); len(got) != 1 {
		t.Fatalf("闭区间单点过滤后点数 = %d，期望 1", len(got))
	}
	if got := h.SnapshotRange(t0.Add(time.Hour), t0.Add(2*time.Hour)); len(got) != 0 {
		t.Fatalf("区间外点数 = %d，期望 0", len(got))
	}
}

func TestPlayerCountHistoryClampsCount(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := newPlayerCountHistory()

	h.Append(t0, 300)
	h.Append(t0.Add(time.Second), -1)

	points := h.SnapshotRange(time.Time{}, time.Time{})
	if len(points) != 2 {
		t.Fatalf("点数 = %d，期望 2", len(points))
	}
	if points[0].Count != 255 {
		t.Fatalf("超上限人数 = %d，期望 255", points[0].Count)
	}
	if points[1].Count != 0 {
		t.Fatalf("负数人数 = %d，期望 0", points[1].Count)
	}
}

func TestPlayerCountHistoryDropsExpiredPoints(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := newPlayerCountHistory()
	h.Append(t0, 1)
	h.Append(t0.Add(time.Second), 2)
	h.Append(t0.Add(playerCountHistoryWindow + time.Minute), 3)

	points := h.SnapshotRange(time.Time{}, time.Time{})
	if len(points) != 1 {
		t.Fatalf("过期后点数 = %d，期望 1", len(points))
	}
	if points[0].Count != 3 {
		t.Fatalf("保留的点人数 = %d，期望 3", points[0].Count)
	}
}

// 修改返回值不应影响内部数据。
func TestPlayerCountHistorySnapshotIsCopy(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	h := newPlayerCountHistory()
	h.Append(t0, 4)

	points := h.SnapshotRange(time.Time{}, time.Time{})
	points[0].Count = 9

	if got := h.SnapshotRange(time.Time{}, time.Time{}); got[0].Count != 4 {
		t.Fatalf("内部数据被外部修改：人数 = %d，期望 4", got[0].Count)
	}
}
