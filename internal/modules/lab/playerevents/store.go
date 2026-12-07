// Package playerevents 记录游戏服务器插件上报的玩家登录/登出事件，并把事件里的
// 当前名称同步到白名单表。
package playerevents

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MaxBatchEvents 是单次上报允许的最大事件条数。
const MaxBatchEvents = 100

const (
	// EventTypeLogin 表示玩家进入服务器。
	EventTypeLogin = "login"
	// EventTypeLogout 表示玩家离开服务器。
	EventTypeLogout = "logout"
)

// Event 是插件上报的一条玩家事件。
type Event struct {
	UUID       string    `json:"uuid"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ValidationError 表示请求内容不合法；整批事件都会被拒绝。
type ValidationError struct{ Message string }

// Error 实现 error 接口。
func (e *ValidationError) Error() string { return e.Message }

func invalid(message string) error { return &ValidationError{Message: message} }

var (
	subscribersMu    sync.Mutex
	subscribers      = make(map[uint64]chan Event)
	nextSubscriberID uint64
)

// Subscribe 订阅新落库的玩家事件；消费过慢时丢弃（播报是尽力而为的）。
func Subscribe() (<-chan Event, func()) {
	subscribersMu.Lock()
	defer subscribersMu.Unlock()

	id := nextSubscriberID
	nextSubscriberID++

	ch := make(chan Event, 256)
	subscribers[id] = ch

	return ch, func() {
		subscribersMu.Lock()
		defer subscribersMu.Unlock()

		if existing, ok := subscribers[id]; ok {
			delete(subscribers, id)
			close(existing)
		}
	}
}

func publish(events []Event) {
	if len(events) == 0 {
		return
	}

	subscribersMu.Lock()
	defer subscribersMu.Unlock()

	for _, ch := range subscribers {
		for _, event := range events {
			select {
			case ch <- event:
			default:
			}
		}
	}
}

// eventKey 是事件在 (uuid, event_type, occurred_at) 唯一键上的字符串表示。
func eventKey(uuid, eventType string, occurredAt time.Time) string {
	return uuid + "|" + eventType + "|" + occurredAt.UTC().Format("2006-01-02T15:04:05.000")
}

// existingEventKeys 返回这批事件里已经落库的键，避免插件重试导致重复播报。
func existingEventKeys(tx *gorm.DB, rows []labmodels.PlayerEvent) (map[string]struct{}, error) {
	keys := make(map[string]struct{}, len(rows))
	if len(rows) == 0 {
		return keys, nil
	}

	placeholders := make([]string, 0, len(rows))
	args := make([]any, 0, len(rows)*3)
	for _, row := range rows {
		placeholders = append(placeholders, "(?,?,?)")
		args = append(args, row.UUID, row.EventType, row.OccurredAt)
	}

	var existing []struct {
		UUID       string
		EventType  string
		OccurredAt time.Time
	}
	query := "SELECT uuid, event_type, occurred_at FROM player_events WHERE (uuid, event_type, occurred_at) IN (" +
		strings.Join(placeholders, ",") + ")"
	if err := tx.Raw(query, args...).Scan(&existing).Error; err != nil {
		return nil, err
	}

	for _, row := range existing {
		keys[eventKey(row.UUID, row.EventType, row.OccurredAt)] = struct{}{}
	}
	return keys, nil
}

// Record 校验并持久化一批玩家事件，同时把每个 UUID 的最新名称同步到白名单表。
// 任一条不合法则整批拒绝，不写数据库。唯一键 (uuid, event_type, occurred_at)
// 使重复上报幂等。返回接受的条数。
func Record(ctx context.Context, events []Event) (int, error) {
	if len(events) == 0 {
		return 0, invalid("events 不能为空")
	}
	if len(events) > MaxBatchEvents {
		return 0, invalid("单次最多提交 100 条事件")
	}

	normalized := make([]Event, 0, len(events))
	for _, event := range events {
		uuid, ok := whitelist.NormalizeUUID(event.UUID)
		if !ok {
			return 0, invalid("uuid 格式不正确")
		}
		name, ok := whitelist.NormalizeName(event.Name)
		if !ok {
			return 0, invalid("name 格式不正确")
		}
		if event.Type != EventTypeLogin && event.Type != EventTypeLogout {
			return 0, invalid("type 必须是 login 或 logout")
		}
		if event.OccurredAt.IsZero() {
			return 0, invalid("occurred_at 不能为空")
		}

		normalized = append(normalized, Event{
			UUID:       uuid,
			Name:       name,
			Type:       event.Type,
			OccurredAt: event.OccurredAt.Truncate(time.Millisecond),
		})
	}

	rows := make([]labmodels.PlayerEvent, 0, len(normalized))
	for _, event := range normalized {
		rows = append(rows, labmodels.PlayerEvent{
			UUID:       event.UUID,
			Name:       event.Name,
			EventType:  event.Type,
			OccurredAt: event.OccurredAt,
		})
	}

	var fresh []Event
	err := store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existing, err := existingEventKeys(tx, rows)
		if err != nil {
			return err
		}

		seen := make(map[string]struct{}, len(normalized))
		for _, event := range normalized {
			key := eventKey(event.UUID, event.Type, event.OccurredAt)
			if _, ok := existing[key]; ok {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			fresh = append(fresh, event)
		}

		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
			return err
		}

		// 只为本次真正落库的事件同步名称：重试的旧批次不再改动白名单里的名称。
		latest := make(map[string]Event, len(fresh))
		for _, event := range fresh {
			if current, ok := latest[event.UUID]; !ok || event.OccurredAt.After(current.OccurredAt) {
				latest[event.UUID] = event
			}
		}

		// UUID 不在白名单中时 updateName 不写任何行。
		for uuid, event := range latest {
			var newest time.Time
			if err := tx.Model(&labmodels.PlayerEvent{}).
				Where("uuid = ?", uuid).
				Select("MAX(occurred_at)").
				Scan(&newest).Error; err != nil {
				return err
			}
			if newest.After(event.OccurredAt) {
				continue
			}
			if err := whitelist.UpdateNameTx(tx, uuid, event.Name); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	publish(fresh)

	return len(events), nil
}
