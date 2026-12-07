package monitors

import (
	"sync"
	"time"
)

// playerCountHistoryWindow 是实时人数历史的保留时长。
const playerCountHistoryWindow = 3 * time.Hour

// playerCountHistoryCapacity 是环形缓冲的初始容量（窗口按 5 秒一点计算）。
const playerCountHistoryCapacity = int(playerCountHistoryWindow / (5 * time.Second))

// PlayerCountPoint 是实时人数历史的一个数据点；Count 用 uint8 压缩存储。
type PlayerCountPoint struct {
	Time  time.Time `json:"time"`
	Count uint8     `json:"count"`
}

type playerCountHistory struct {
	mu     sync.RWMutex
	points []PlayerCountPoint
}

func newPlayerCountHistory() *playerCountHistory {
	return &playerCountHistory{points: make([]PlayerCountPoint, 0, playerCountHistoryCapacity)}
}

// Append 追加一个数据点，并丢弃早于保留窗口的点。
func (h *playerCountHistory) Append(at time.Time, count int64) {
	switch {
	case count < 0:
		count = 0
	case count > 255:
		count = 255
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.points = append(h.points, PlayerCountPoint{Time: at, Count: uint8(count)})

	cutoff := at.Add(-playerCountHistoryWindow)
	drop := 0
	for drop < len(h.points) && h.points[drop].Time.Before(cutoff) {
		drop++
	}
	if drop > 0 {
		h.points = append(h.points[:0], h.points[drop:]...)
	}
}

// SnapshotRange 返回 Time 在 [from, to] 内的点副本；from/to 为零值时该侧不设边界。
func (h *playerCountHistory) SnapshotRange(from, to time.Time) []PlayerCountPoint {
	h.mu.RLock()
	defer h.mu.RUnlock()

	result := make([]PlayerCountPoint, 0, len(h.points))
	for _, point := range h.points {
		if !from.IsZero() && point.Time.Before(from) {
			continue
		}
		if !to.IsZero() && point.Time.After(to) {
			continue
		}
		result = append(result, point)
	}
	return result
}
