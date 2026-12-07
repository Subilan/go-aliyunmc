package labmodels

import "time"

// PlayerEvent 是游戏服务器插件上报的玩家登录/登出事件。
//
// (uuid, event_type, occurred_at) 唯一：插件重试同一事件时复用相同的 occurred_at，
// 服务端以唯一键保证幂等，重复上报不会产生新行。
type PlayerEvent struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	UUID       string    `gorm:"size:36;not null;uniqueIndex:idx_player_events_identity,priority:1" json:"uuid"`
	Name       string    `gorm:"size:16;not null" json:"name"`
	EventType  string    `gorm:"size:16;not null;uniqueIndex:idx_player_events_identity,priority:2" json:"event_type"`
	OccurredAt time.Time `gorm:"not null;uniqueIndex:idx_player_events_identity,priority:3;index:idx_player_events_occurred_at" json:"occurred_at"`
	CreatedAt  time.Time `gorm:"not null" json:"created_at"`
}

// TableName 返回事件表名。
func (PlayerEvent) TableName() string { return "player_events" }
