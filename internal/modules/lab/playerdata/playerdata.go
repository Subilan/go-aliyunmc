package playerdata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/cache"
	"github.com/Subilan/go-aliyunmc/internal/common/paths"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mc"
)

const (
	// dataCacheTTL 是远端数据缓存的有效期，需短于文件同步的轮询间隔。
	dataCacheTTL = 30 * time.Second
)

// CacheRoot 返回远端数据缓存根目录。
func CacheRoot() string {
	return paths.CacheDir()
}

// StatsDir 返回玩家统计数据目录。
func StatsDir() string {
	return filepath.Join(CacheRoot(), "player_stats")
}

// AdvancementsDir 返回玩家成就数据目录。
func AdvancementsDir() string {
	return filepath.Join(CacheRoot(), "player_advancements")
}

var (
	uuidCache     = cache.New[[]string](dataCacheTTL, 1)
	statsCache    = cache.New[json.RawMessage](dataCacheTTL, 1024)
	progressCache = cache.New[AdvancementProgress](dataCacheTTL, 1024)
)

// CategoryProgress holds per-category advancement counts
type CategoryProgress struct {
	Category  string `json:"category"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
}

// AdvancementProgress holds overall advancement completion
type AdvancementProgress struct {
	Total      int                `json:"total"`
	Completed  int                `json:"completed"`
	Categories []CategoryProgress `json:"categories"`
}

// ReadStats reads the raw Minecraft stats JSON for a player
func ReadStats(uuid string) (json.RawMessage, error) {
	return statsCache.GetOrLoad(uuid, func() (json.RawMessage, error) {
		data, err := os.ReadFile(filepath.Join(StatsDir(), uuid+".json"))

		if err != nil {
			return nil, err
		}

		var wrapper struct {
			Stats       json.RawMessage `json:"stats"`
			DataVersion int             `json:"DataVersion"`
		}

		if err := json.Unmarshal(data, &wrapper); err != nil {
			return nil, err
		}

		return wrapper.Stats, nil
	})
}

// ReadAdvancementProgress computes advancement completion for a player
func ReadAdvancementProgress(uuid string) AdvancementProgress {
	progress, err := progressCache.GetOrLoad(uuid, func() (AdvancementProgress, error) {
		return computeAdvancementProgress(uuid)
	})
	if err != nil {
		return AdvancementProgress{Total: len(mc.Advancements())}
	}
	return progress
}

func computeAdvancementProgress(uuid string) (AdvancementProgress, error) {
	type rawAchievement struct {
		Done bool `json:"done"`
	}

	advancements := mc.Advancements()

	data, err := os.ReadFile(filepath.Join(AdvancementsDir(), uuid+".json"))
	if err != nil {
		return AdvancementProgress{}, err
	}

	var rawData map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawData); err != nil {
		return AdvancementProgress{}, err
	}

	completed := 0
	categoryCompleted := make(map[string]int)
	categoryTotal := make(map[string]int)

	for key := range rawData {
		var raw rawAchievement
		if err := json.Unmarshal(rawData[key], &raw); err != nil {
			continue
		}
		if !raw.Done {
			continue
		}
		if _, known := advancements[key]; !known {
			continue
		}
		completed++
		category := AdvancementCategory(key)
		categoryCompleted[category]++
	}

	for key := range advancements {
		category := AdvancementCategory(key)
		categoryTotal[category]++
	}

	categories := make([]CategoryProgress, 0, len(categoryTotal))
	for _, cat := range []string{"story", "husbandry", "adventure", "nether", "end"} {
		total, ok := categoryTotal[cat]
		if !ok {
			continue
		}
		categories = append(categories, CategoryProgress{
			Category:  "minecraft:" + cat,
			Completed: categoryCompleted[cat],
			Total:     total,
		})
	}

	return AdvancementProgress{
		Total:      len(advancements),
		Completed:  completed,
		Categories: categories,
	}, nil
}

// AdvancementCategory extracts the category from an advancement key
func AdvancementCategory(key string) string {
	after, ok := strings.CutPrefix(key, "minecraft:")
	if !ok {
		return ""
	}
	before, _, found := strings.Cut(after, "/")
	if !found {
		return after
	}
	return before
}

// ReadMinecraftPlaytime reads the playtime (in seconds) from the player's stats JSON
func ReadMinecraftPlaytime(uuid string) (float64, error) {
	stats, err := ReadStats(uuid)
	if err != nil {
		return 0, err
	}

	var data struct {
		Custom map[string]float64 `json:"minecraft:custom"`
	}
	if err := json.Unmarshal(stats, &data); err != nil {
		return 0, err
	}

	return data.Custom["minecraft:play_time"], nil
}

// ListPlayerUUIDs returns all UUIDs that have stats files
func ListPlayerUUIDs() ([]string, error) {
	return uuidCache.GetOrLoad("uuids", func() ([]string, error) {
		entries, err := os.ReadDir(StatsDir())
		if err != nil {
			return nil, err
		}

		var uuids []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".json") {
				continue
			}
			uuid := strings.TrimSuffix(name, ".json")
			uuids = append(uuids, uuid)
		}
		return uuids, nil
	})
}
