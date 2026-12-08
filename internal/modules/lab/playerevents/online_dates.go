package playerevents

import (
	"database/sql"
	"slices"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/timezone"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"
)

// playerEventRow 是推导在线日期所需的字段。
type playerEventRow struct {
	UUID       string
	EventType  string
	OccurredAt time.Time
}

// OnlineDates 返回玩家在线过的日期（本地时区、升序去重）。
//
// 会话配对规则：login 开启会话，logout 关闭会话并把 [login 日期, logout 日期]
// 全部计入；没有 logout 的会话按「允许跨一天」收尾（跨两天以上兜底到 login 次日末尾）；
// 没有 login 的 logout 计入 logout 当天。
func OnlineDates(uuid string) []time.Time {
	normalized, ok := whitelist.NormalizeUUID(uuid)
	if !ok {
		return []time.Time{}
	}

	var events []playerEventRow
	if err := store.DB.Raw(
		"SELECT event_type, occurred_at FROM player_events WHERE uuid = ? ORDER BY occurred_at ASC, id ASC",
		normalized,
	).Scan(&events).Error; err != nil {
		return []time.Time{}
	}

	return datesFromEvents(events)
}

// LastSeen 返回玩家最后一次事件时间；没有事件时返回 nil。
func LastSeen(uuid string) *time.Time {
	normalized, ok := whitelist.NormalizeUUID(uuid)
	if !ok {
		return nil
	}

	var lastSeen sql.NullTime
	if err := store.DB.Raw(
		"SELECT MAX(occurred_at) FROM player_events WHERE uuid = ?",
		normalized,
	).Row().Scan(&lastSeen); err != nil || !lastSeen.Valid {
		return nil
	}

	value := lastSeen.Time
	return &value
}

// JoinStreak 返回基于 OnlineDates 的最长连续在线天数。
func JoinStreak(uuid string) int {
	return ComputeJoinStreak(OnlineDates(uuid))
}

// BatchOnlineDates 批量返回 uuid → 在线日期。
func BatchOnlineDates(uuids []string) (map[string][]time.Time, error) {
	normalized := make([]string, 0, len(uuids))
	seen := make(map[string]struct{}, len(uuids))
	for _, uuid := range uuids {
		value, ok := whitelist.NormalizeUUID(uuid)
		if !ok {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}

	result := make(map[string][]time.Time, len(normalized))
	if len(normalized) == 0 {
		return result, nil
	}

	var events []playerEventRow
	if err := store.DB.Raw(
		"SELECT uuid, event_type, occurred_at FROM player_events WHERE uuid IN ? ORDER BY uuid, occurred_at ASC, id ASC",
		normalized,
	).Scan(&events).Error; err != nil {
		return nil, err
	}

	grouped := make(map[string][]playerEventRow, len(normalized))
	for _, event := range events {
		grouped[event.UUID] = append(grouped[event.UUID], event)
	}
	for _, uuid := range normalized {
		result[uuid] = datesFromEvents(grouped[uuid])
	}

	return result, nil
}

// ComputeJoinStreak 由升序日期计算最长连续天数。
func ComputeJoinStreak(dates []time.Time) int {
	if len(dates) == 0 {
		return 0
	}

	maxStreak := 1
	currentStreak := 1
	day := 24 * time.Hour

	for i := 1; i < len(dates); i++ {
		if dates[i].Sub(dates[i-1]) == day {
			currentStreak++
		} else {
			if currentStreak > maxStreak {
				maxStreak = currentStreak
			}
			currentStreak = 1
		}
	}
	if currentStreak > maxStreak {
		maxStreak = currentStreak
	}

	return maxStreak
}

func datesFromEvents(events []playerEventRow) []time.Time {
	return datesFromEventsAt(events, timezone.Now())
}

// datesFromEventsAt 与 datesFromEvents 相同，但用调用方给定的 now 判断未闭合会话的收尾。
func datesFromEventsAt(events []playerEventRow, now time.Time) []time.Time {
	seen := make(map[string]time.Time)
	addDay := func(at time.Time) {
		day := dateOf(at)
		seen[day.Format("2006-01-02")] = day
	}
	addRange := func(start, end time.Time) {
		addDay(start)
		day := dateOf(start)
		last := dateOf(end)
		for day.Before(last) {
			day = day.AddDate(0, 0, 1)
			addDay(day)
		}
	}

	var openLogin *time.Time
	for _, event := range events {
		switch event.EventType {
		case EventTypeLogin:
			if openLogin != nil {
				addDay(*openLogin)
			}
			at := event.OccurredAt
			openLogin = &at
		case EventTypeLogout:
			if openLogin != nil {
				addRange(*openLogin, event.OccurredAt)
				openLogin = nil
			} else {
				addDay(event.OccurredAt)
			}
		}
	}
	if openLogin != nil {
		// 未闭合会话：插件漏发 logout。允许跨一天；跨两天以上说明上报异常，
		// 兜底到 login 次日的末尾，避免一个挂起的 login 永久拉长在线天数。
		end := now
		if limit := dateOf(*openLogin).AddDate(0, 0, 2).Add(-time.Nanosecond); end.After(limit) {
			end = limit
		}
		addRange(*openLogin, end)
	}

	dates := make([]time.Time, 0, len(seen))
	for _, day := range seen {
		dates = append(dates, day)
	}
	slices.SortFunc(dates, func(a, b time.Time) int { return a.Compare(b) })

	return dates
}

func dateOf(at time.Time) time.Time {
	return timezone.StartOfDay(at)
}
