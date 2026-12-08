// Package whitelist 管理白名单事实源 whitelist_entries 表。
//
// 游戏服务器插件通过 /plugin-v1/whitelist 只读接口读取启用条目；后端是唯一
// 写入方。停用只把 active 置为 false，永不物理删除，因此历史排行榜仍能解析名称。
//
// uuid 是唯一身份；name 只是当前名称的缓存快照，由玩家事件与定时刷新维护，
// 改名后旧名可能被其他账号占用，因此名称不唯一。
package whitelist

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrPlayerNotFound 表示 Mojang 没有该游戏名或 UUID 对应的账号。
	ErrPlayerNotFound = errors.New("玩家不存在")
	// ErrInvalidName 表示游戏名不合法。
	ErrInvalidName = errors.New("游戏名格式不正确")
	// ErrInvalidUUID 表示调用方提供的 UUID 不合法。
	ErrInvalidUUID = errors.New("UUID 格式不正确")
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

var gameNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

var (
	dashedUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	plainUUIDPattern  = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// ListQuery 是白名单列表的查询条件。
type ListQuery struct {
	Keyword string
	Active  *bool
	Limit   int
	Offset  int
}

// ListedEntry 是列表中的一行，附带该条目当前绑定到的站点用户名。
type ListedEntry struct {
	labmodels.WhitelistEntry
	BoundUsername *string `json:"bound_username"`
}

// List 返回白名单列表与总数。keyword 匹配名称模糊或 UUID 精确；它只影响列表
// 展示，不参与身份解析。
func List(q ListQuery) ([]ListedEntry, int64, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	offset := max(q.Offset, 0)

	base := func() *gorm.DB {
		tx := store.DB.Model(&labmodels.WhitelistEntry{})
		if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
			tx = tx.Where("name LIKE ? OR uuid = ?", "%"+keyword+"%", strings.ToLower(keyword))
		}
		if q.Active != nil {
			tx = tx.Where("active = ?", *q.Active)
		}
		return tx
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	entries := make([]labmodels.WhitelistEntry, 0, limit)
	if err := base().
		Order("name ASC, uuid ASC").
		Limit(limit).
		Offset(offset).
		Find(&entries).Error; err != nil {
		return nil, 0, err
	}

	items := make([]ListedEntry, 0, len(entries))
	uuids := make([]string, 0, len(entries))
	for _, entry := range entries {
		items = append(items, ListedEntry{WhitelistEntry: entry})
		uuids = append(uuids, entry.UUID)
	}

	// 绑定用户名单独查询再在内存中合并：users.whitelist_uuid 与本表 uuid 的
	// 排序规则不保证一致（历史库可能由 AutoMigrate 建表），JOIN 会直接报
	// Illegal mix of collations，而单表 IN 查询不受影响。
	if len(uuids) == 0 {
		return items, total, nil
	}

	var bindings []struct {
		WhitelistUUID string
		Username      string
	}
	if err := store.DB.Model(&models.User{}).
		Select("whitelist_uuid", "username").
		Where("whitelist_uuid IN ?", uuids).
		Find(&bindings).Error; err != nil {
		return nil, 0, err
	}

	usernames := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		usernames[binding.WhitelistUUID] = binding.Username
	}
	for i := range items {
		if username, ok := usernames[items[i].UUID]; ok {
			items[i].BoundUsername = &username
		}
	}

	return items, total, nil
}

// Add 按游戏名向 Mojang 解析 UUID，并以 Mojang 返回的规范名称新增或重新
// 启用条目。名称不唯一：改名后旧名可能被其他账号占用。
func Add(ctx context.Context, name string) (*labmodels.WhitelistEntry, error) {
	storedName, ok := NormalizeName(name)
	if !ok {
		return nil, ErrInvalidName
	}

	playerUUID, canonicalName, err := ResolveUUID(ctx, storedName)
	if err != nil {
		return nil, err
	}
	if storedName, ok = NormalizeName(canonicalName); !ok {
		return nil, ErrInvalidName
	}

	entry := &labmodels.WhitelistEntry{}
	err = store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("uuid = ?", playerUUID).
			Take(entry).Error
		switch {
		case err == nil:
			if err := tx.Model(entry).
				Updates(map[string]any{"name": storedName, "active": true}).Error; err != nil {
				return err
			}
			return tx.First(entry, entry.ID).Error
		case errors.Is(err, gorm.ErrRecordNotFound):
			*entry = labmodels.WhitelistEntry{UUID: playerUUID, Name: storedName, Active: true}
			return tx.Create(entry).Error
		default:
			return err
		}
	})
	if err != nil {
		return nil, err
	}

	return entry, nil
}

// Activate 按 UUID 重新启用一个白名单条目。UUID 不合法或不存在时返回
// gorm.ErrRecordNotFound。名称保持不变，由定时刷新兜底修正。
func Activate(uuid string) (*labmodels.WhitelistEntry, error) {
	normalized, ok := NormalizeUUID(uuid)
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}

	entry := &labmodels.WhitelistEntry{}
	err := store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("uuid = ?", normalized).
			Take(entry).Error; err != nil {
			return err
		}
		if entry.Active {
			return nil
		}
		return tx.Model(entry).Update("active", true).Error
	})
	if err != nil {
		return nil, err
	}

	return entry, nil
}

// Deactivate 停用一个白名单条目并清除指向它的用户绑定。
func Deactivate(uuid string) error {
	normalized, ok := NormalizeUUID(uuid)
	if !ok {
		return gorm.ErrRecordNotFound
	}

	return store.DB.Transaction(func(tx *gorm.DB) error {
		var entry labmodels.WhitelistEntry
		if err := tx.Where("uuid = ?", normalized).Take(&entry).Error; err != nil {
			return err
		}

		if err := tx.Model(&labmodels.WhitelistEntry{}).
			Where("uuid = ?", normalized).
			Update("active", false).Error; err != nil {
			return err
		}

		return tx.Model(&models.User{}).
			Where("whitelist_uuid = ?", normalized).
			Update("whitelist_uuid", nil).Error
	})
}

// Entry 是插件接口使用的精简白名单条目。
type Entry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// ActiveList 返回全部启用条目的 UUID 与名称，按名称、UUID 排序。只读取两列，
// 供 /plugin-v1/whitelist 使用。
func ActiveList() ([]Entry, error) {
	entries := make([]Entry, 0, 32)
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Select("uuid", "name").
		Where("active = ?", true).
		Order("name ASC, uuid ASC").
		Find(&entries).Error; err != nil {
		return nil, err
	}
	return entries, nil
}

// ActiveEntries 返回全部启用的条目，按名称、UUID 排序。
func ActiveEntries() ([]labmodels.WhitelistEntry, error) {
	entries := make([]labmodels.WhitelistEntry, 0, 32)
	if err := store.DB.
		Where("active = ?", true).
		Order("name ASC, uuid ASC").
		Find(&entries).Error; err != nil {
		return nil, err
	}
	return entries, nil
}

// FindActiveByUUID 按 UUID 查找启用的条目；UUID 不合法时返回 gorm.ErrRecordNotFound。
func FindActiveByUUID(uuid string) (*labmodels.WhitelistEntry, error) {
	normalized, ok := NormalizeUUID(uuid)
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}

	entry := &labmodels.WhitelistEntry{}
	if err := store.DB.
		Where("uuid = ? AND active = ?", normalized, true).
		Take(entry).Error; err != nil {
		return nil, err
	}
	return entry, nil
}

// UpdateName 把指定 UUID 的条目名称更新为 name；UUID 不存在时静默成功。
// 名称未变化时不产生写操作。
func UpdateName(ctx context.Context, uuid, name string) error {
	return UpdateNameTx(store.DB.WithContext(ctx), uuid, name)
}

// UpdateNameTx 与 UpdateName 相同，但在调用方给定的事务中执行。
func UpdateNameTx(tx *gorm.DB, uuid, name string) error {
	_, err := updateName(tx, uuid, name)
	return err
}

// updateName 返回实际更新行数。name 列是不区分大小写的排序规则，因此比较时
// 显式按字节比较，否则仅大小写不同的改名会被当成“没有变化”。
func updateName(tx *gorm.DB, uuid, name string) (int64, error) {
	normalizedUUID, ok := NormalizeUUID(uuid)
	if !ok {
		return 0, ErrInvalidUUID
	}
	normalizedName, ok := NormalizeName(name)
	if !ok {
		return 0, ErrInvalidName
	}

	result := tx.Model(&labmodels.WhitelistEntry{}).
		Where("uuid = ? AND BINARY name <> ?", normalizedUUID, normalizedName).
		Update("name", normalizedName)
	return result.RowsAffected, result.Error
}

// RefreshNames 遍历全部白名单条目，用 resolve 获取当前名称并更新有变化的行。
// resolve 返回 ErrPlayerNotFound 时跳过；其他错误交给 onError 后继续。
// 返回实际更新行数；只有读取数据库失败才返回 error。
func RefreshNames(
	ctx context.Context,
	resolve func(context.Context, string) (string, error),
	onError func(uuid string, err error),
) (int, error) {
	names, err := NameMap()
	if err != nil {
		return 0, err
	}

	report := func(uuid string, err error) {
		if onError != nil {
			onError(uuid, err)
		}
	}

	updated := 0
	for uuid, current := range names {
		if ctx.Err() != nil {
			return updated, nil
		}

		name, err := resolve(ctx, uuid)
		if err != nil {
			if !errors.Is(err, ErrPlayerNotFound) {
				report(uuid, err)
			}
			continue
		}
		if name == current {
			continue
		}
		rows, err := updateName(store.DB.WithContext(ctx), uuid, name)
		if err != nil {
			report(uuid, err)
			continue
		}
		if rows > 0 {
			updated++
		}
	}

	return updated, nil
}

// NameMap 返回全部条目（含已停用）的 UUID→名称映射，用于解析历史数据。
func NameMap() (map[string]string, error) {
	var rows []struct {
		UUID string
		Name string
	}
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Select("uuid", "name").
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.UUID] = row.Name
	}
	return names, nil
}

// LookupName 返回单个 UUID 的名称，查不到或出错时返回空字符串。
func LookupName(uuid string) string {
	if uuid == "" {
		return ""
	}
	var names []string
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Where("uuid = ?", strings.ToLower(uuid)).
		Limit(1).
		Pluck("name", &names).Error; err != nil {
		return ""
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// NormalizeName 去除首尾空白并校验 Minecraft 游戏名格式。
func NormalizeName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if !gameNamePattern.MatchString(name) {
		return "", false
	}
	return name, true
}

// NormalizeUUID 把 UUID 规范化为小写虚线格式；不合法时返回 false。
func NormalizeUUID(raw string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if dashedUUIDPattern.MatchString(normalized) {
		return normalized, true
	}
	if !plainUUIDPattern.MatchString(normalized) {
		return "", false
	}
	return normalized[0:8] + "-" + normalized[8:12] + "-" + normalized[12:16] + "-" +
		normalized[16:20] + "-" + normalized[20:32], true
}
