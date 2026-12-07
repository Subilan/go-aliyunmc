package playerevents

import (
	"context"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
)

// CountPoint 是人数历史的一个网格点。
type CountPoint struct {
	Time  time.Time `json:"time"`
	Count int       `json:"count"`
}

// CountHistory 把 [from, to] 按 step 拆成时间网格，逐点返回该时刻的真实在线人数。
// 事件时间 <= 网格点时间才计入该点；from 与 to 可以相等。
func CountHistory(ctx context.Context, from, to time.Time, step time.Duration) ([]CountPoint, error) {
	if to.Before(from) || step <= 0 {
		return []CountPoint{}, nil
	}

	db := store.DB.WithContext(ctx)

	var baseline int
	if err := db.Raw(
		"SELECT COALESCE(SUM(CASE event_type WHEN ? THEN 1 ELSE -1 END), 0) FROM player_events WHERE occurred_at < ?",
		EventTypeLogin, from,
	).Scan(&baseline).Error; err != nil {
		return nil, err
	}
	if baseline < 0 {
		baseline = 0
	}

	var events []struct {
		OccurredAt time.Time
		EventType  string
	}
	if err := db.Raw(
		"SELECT occurred_at, event_type FROM player_events WHERE occurred_at >= ? AND occurred_at <= ? ORDER BY occurred_at ASC, id ASC",
		from, to,
	).Scan(&events).Error; err != nil {
		return nil, err
	}

	points := make([]CountPoint, 0, int(to.Sub(from)/step)+1)
	count := baseline
	cursor := 0

	for t := from; !t.After(to); t = t.Add(step) {
		for cursor < len(events) && !events[cursor].OccurredAt.After(t) {
			if events[cursor].EventType == EventTypeLogin {
				count++
			} else {
				count--
			}
			cursor++
		}
		if count < 0 {
			count = 0
		}
		points = append(points, CountPoint{Time: t, Count: count})
	}

	return points, nil
}
