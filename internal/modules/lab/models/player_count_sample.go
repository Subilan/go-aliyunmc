package labmodels

import "time"

// PlayerListSample 表示一次在线玩家列表采样数据点。
//
// Deprecated: 采样器已移除，本表不再读写，仅为保留历史数据而留在 schema 中。
type PlayerListSample struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	CreatedAt   time.Time `gorm:"not null;index" json:"time"`
	PlayerNames string    `gorm:"not null" json:"playerNames"`
}
