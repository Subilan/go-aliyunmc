package labmodels

import "time"

// WhitelistEntry 是白名单事实源。游戏服务器插件通过 /plugin-v1/whitelist
// 只读接口读取启用条目，因此该接口的字段与筛选语义是对插件的契约。
//
// name 是可变的当前名称缓存，由插件上报的玩家事件与定时任务向 Mojang 刷新维护；
// 只有 uuid 是唯一身份，名称不唯一（改名后旧名可能被他人占用）。因此 name 不建
// 唯一索引，也不参与身份解析。
type WhitelistEntry struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UUID      string    `gorm:"size:36;not null;uniqueIndex:idx_whitelist_entries_uuid" json:"uuid"`
	Name      string    `gorm:"size:16;not null;index:idx_whitelist_entries_name" json:"name"`
	Active    bool      `gorm:"not null;default:true;index:idx_whitelist_entries_active" json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
