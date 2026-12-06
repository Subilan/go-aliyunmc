package labmodels

import "time"

// WhitelistEntry 是白名单事实源。游戏服务器插件通过 /plugin-v1/whitelist
// 只读接口读取启用条目，因此该接口的字段与筛选语义是对插件的契约。
//
// name 不建唯一索引：Minecraft 改名后旧名可能被他人占用，唯一索引会让
// 停用行永久占名；active 范围内的名称唯一由后端在事务内校验。
type WhitelistEntry struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UUID      string    `gorm:"size:36;not null;uniqueIndex:idx_whitelist_entries_uuid" json:"uuid"`
	Name      string    `gorm:"size:16;not null;index:idx_whitelist_entries_name" json:"name"`
	Active    bool      `gorm:"not null;default:true;index:idx_whitelist_entries_active" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
