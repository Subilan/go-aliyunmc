package leaderboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/testutil"
	labmodels "github.com/Subilan/go-aliyunmc/internal/modules/lab/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"
)

// 停用白名单条目只影响插件判定与用户绑定，历史排行榜行仍要能解析出名称。
func TestLeaderboardKeepsDeactivatedPlayerName(t *testing.T) {
	cleanup, err := testutil.OpenMySQLTestDB()
	if err != nil {
		t.Fatalf("准备测试数据库失败: %v", err)
	}
	defer cleanup()

	stateDir := t.TempDir()
	t.Setenv("GO_ALIYUNMC_STATE_DIR", stateDir)

	retiredUUID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	stayerUUID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

	statsDir := filepath.Join(stateDir, "state", "cache", "player_stats")
	if err := os.MkdirAll(statsDir, 0o755); err != nil {
		t.Fatalf("创建统计目录失败: %v", err)
	}

	payload, err := json.Marshal(map[string]any{
		"DataVersion": 1,
		"stats": map[string]any{
			"minecraft:custom": map[string]any{"minecraft:play_time": 36000.0},
		},
	})
	if err != nil {
		t.Fatalf("序列化统计数据失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(statsDir, retiredUUID+".json"), payload, 0o644); err != nil {
		t.Fatalf("写入统计数据失败: %v", err)
	}

	// 两个条目，保证停用其中一个不会触发最后一条保护。
	if err := store.DB.Create(&labmodels.WhitelistEntry{
		UUID: retiredUUID, Name: "RetiredPlayer", Active: true,
	}).Error; err != nil {
		t.Fatalf("添加白名单失败: %v", err)
	}
	if err := store.DB.Create(&labmodels.WhitelistEntry{
		UUID: stayerUUID, Name: "StayerPlayer", Active: true,
	}).Error; err != nil {
		t.Fatalf("添加白名单失败: %v", err)
	}

	before, err := computeLeaderboard("minecraft_playtime")
	if err != nil {
		t.Fatalf("计算榜单失败: %v", err)
	}
	if entryFor(before, retiredUUID) == nil {
		t.Fatal("停用前榜单应包含该玩家")
	}

	if err := whitelist.Deactivate(retiredUUID); err != nil {
		t.Fatalf("停用失败: %v", err)
	}

	var entryDeactivated struct {
		Active bool
	}
	if err := store.DB.Table("whitelist_entries").
		Select("active").Where("uuid = ?", retiredUUID).
		Scan(&entryDeactivated).Error; err != nil {
		t.Fatalf("读取条目失败: %v", err)
	}
	if entryDeactivated.Active {
		t.Fatal("条目应已停用")
	}

	after, err := computeLeaderboard("minecraft_playtime")
	if err != nil {
		t.Fatalf("停用后计算榜单失败: %v", err)
	}

	entry := entryFor(after, retiredUUID)
	if entry == nil {
		t.Fatal("停用后榜单不应丢失该玩家的历史行")
	}
	if entry.PlayerName != "RetiredPlayer" {
		t.Fatalf("停用后名称 = %q, want RetiredPlayer", entry.PlayerName)
	}
}

func entryFor(entries []Entry, uuid string) *Entry {
	for i := range entries {
		if entries[i].UUID == uuid {
			return &entries[i]
		}
	}
	return nil
}
