package whitelist

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		panic(err)
	}

	code := m.Run()

	cleanup()
	os.Exit(code)
}

const (
	uuidA = "11111111-1111-1111-1111-111111111111"
	uuidB = "22222222-2222-2222-2222-222222222222"
)

func resetTables(t *testing.T) {
	t.Helper()

	if err := store.DB.Exec("DELETE FROM whitelist_entries").Error; err != nil {
		t.Fatalf("清理白名单表失败: %v", err)
	}
	if err := store.DB.Exec("DELETE FROM users").Error; err != nil {
		t.Fatalf("清理用户表失败: %v", err)
	}
}

// seedEntry 直接写入白名单行，避免测试依赖 Mojang。
func seedEntry(t *testing.T, name, uuid string) *labmodels.WhitelistEntry {
	t.Helper()

	entry := &labmodels.WhitelistEntry{UUID: uuid, Name: name, Active: true}
	if err := store.DB.Create(entry).Error; err != nil {
		t.Fatalf("写入白名单 %s 失败: %v", name, err)
	}
	return entry
}

func countEntries(t *testing.T) int64 {
	t.Helper()

	var count int64
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("统计白名单失败: %v", err)
	}
	return count
}

func TestAddRejectsInvalidName(t *testing.T) {
	resetTables(t)

	if _, err := Add(context.Background(), "bad name"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("err = %v, want ErrInvalidName", err)
	}
}

func TestActivateReenablesEntry(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)
	if err := Deactivate(uuidA); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	entry, err := Activate(uuidA)
	if err != nil {
		t.Fatalf("启用失败: %v", err)
	}
	if !entry.Active || entry.UUID != uuidA || entry.Name != "Alice" {
		t.Fatalf("启用结果不符合预期: %+v", entry)
	}

	reloaded, err := FindActiveByUUID(uuidA)
	if err != nil || reloaded.UUID != uuidA {
		t.Fatalf("启用后应可被 FindActiveByUUID 命中: entry=%+v err=%v", reloaded, err)
	}
}

func TestActivateUnknownUUID(t *testing.T) {
	resetTables(t)

	if _, err := Activate(uuidA); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("未知 UUID 返回 %v，want ErrRecordNotFound", err)
	}
	if _, err := Activate("not-a-uuid"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("非法 UUID 返回 %v，want ErrRecordNotFound", err)
	}
}

func TestDeactivateClearsUserBinding(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)
	seedEntry(t, "Bob", uuidB)

	bindUUID := uuidA
	bound := models.User{Username: "bound_user", PasswordHash: "x", WhitelistUUID: &bindUUID}
	if err := store.DB.Create(&bound).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}

	if err := Deactivate(uuidA); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	var reloaded labmodels.WhitelistEntry
	if err := store.DB.Where("uuid = ?", uuidA).Take(&reloaded).Error; err != nil {
		t.Fatalf("读取条目失败: %v", err)
	}
	if reloaded.Active {
		t.Fatal("条目应已停用")
	}

	var user models.User
	if err := store.DB.Where("id = ?", bound.ID).Take(&user).Error; err != nil {
		t.Fatalf("读取用户失败: %v", err)
	}
	if user.WhitelistUUID != nil {
		t.Fatalf("绑定应被清空，实际为 %q", *user.WhitelistUUID)
	}
}

// 原版 Java 服务器的 op 不受白名单限制，清空白名单不会把服锁死，因此允许停用最后一条。
func TestDeactivateLastEntryIsAllowed(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)

	if err := Deactivate(uuidA); err != nil {
		t.Fatalf("停用最后一条失败: %v", err)
	}

	active, err := ActiveEntries()
	if err != nil {
		t.Fatalf("ActiveEntries 失败: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("停用后应无启用条目，实际 %d 条", len(active))
	}

	if err := Deactivate(uuidB); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("未知 UUID 应返回 ErrRecordNotFound，实际 %v", err)
	}
}

func TestNameMapIncludesInactive(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)
	seedEntry(t, "Bob", uuidB)
	if err := Deactivate(uuidA); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	names, err := NameMap()
	if err != nil {
		t.Fatalf("NameMap 失败: %v", err)
	}
	if names[uuidA] != "Alice" || names[uuidB] != "Bob" {
		t.Fatalf("NameMap 应包含停用条目的名称，实际 %v", names)
	}

	if got := LookupName(uuidA); got != "Alice" {
		t.Fatalf("LookupName(停用 UUID) = %q, want Alice", got)
	}
	if got := LookupName("99999999-9999-9999-9999-999999999999"); got != "" {
		t.Fatalf("未知 UUID 应返回空字符串，实际 %q", got)
	}

	active, err := ActiveEntries()
	if err != nil {
		t.Fatalf("ActiveEntries 失败: %v", err)
	}
	if len(active) != 1 || active[0].UUID != uuidB {
		t.Fatalf("启用条目不符合预期: %+v", active)
	}

	if _, err := FindActiveByUUID(uuidA); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("停用条目不应被 UUID 命中，实际 %v", err)
	}
	if entry, err := FindActiveByUUID(uuidB); err != nil || entry.UUID != uuidB {
		t.Fatalf("启用条目应被 UUID 命中，entry=%+v err=%v", entry, err)
	}
}

func TestListFiltersAndBinding(t *testing.T) {
	resetTables(t)

	seedEntry(t, "Alice", uuidA)
	seedEntry(t, "Bob", uuidB)
	if err := Deactivate(uuidB); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	bindUUID := uuidA
	bound := models.User{Username: "alice_user", PasswordHash: "x", WhitelistUUID: &bindUUID}
	if err := store.DB.Create(&bound).Error; err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}

	activeOnly := true
	items, total, err := List(ListQuery{Active: &activeOnly, Limit: 10})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("启用过滤失败: total=%d items=%d", total, len(items))
	}
	if items[0].UUID != uuidA || items[0].BoundUsername == nil || *items[0].BoundUsername != "alice_user" {
		t.Fatalf("列表项不符合预期: %+v", items[0])
	}

	items, total, err = List(ListQuery{Keyword: "bo", Limit: 10})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].UUID != uuidB {
		t.Fatalf("关键字过滤失败: total=%d items=%+v", total, items)
	}

	items, total, err = List(ListQuery{Keyword: uuidB, Limit: 10})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].UUID != uuidB {
		t.Fatalf("UUID 精确匹配失败: total=%d items=%+v", total, items)
	}
}

// name 列是不区分大小写的排序规则：仅大小写变化的改名也必须落库并计入刷新数。
func TestRenameIgnoresCaseInsensitiveCollation(t *testing.T) {
	resetTables(t)
	seedEntry(t, "Alice", uuidA)

	if err := UpdateName(context.Background(), uuidA, "ALICE"); err != nil {
		t.Fatalf("改名失败: %v", err)
	}

	var name string
	if err := store.DB.Model(&labmodels.WhitelistEntry{}).
		Where("uuid = ?", uuidA).
		Pluck("name", &name).Error; err != nil {
		t.Fatalf("读取名称失败: %v", err)
	}
	if name != "ALICE" {
		t.Fatalf("名称 = %q，期望 ALICE", name)
	}

	updated, err := RefreshNames(
		context.Background(),
		func(context.Context, string) (string, error) { return "Alice", nil },
		nil,
	)
	if err != nil {
		t.Fatalf("刷新失败: %v", err)
	}
	if updated != 1 {
		t.Fatalf("刷新更新行数 = %d，期望 1", updated)
	}
}
