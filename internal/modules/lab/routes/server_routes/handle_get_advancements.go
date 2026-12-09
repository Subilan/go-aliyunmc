package server_routes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mc"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerdata"

	"github.com/gin-gonic/gin"
)

type rawAchievement struct {
	Criteria map[string]string `json:"criteria"`
	Done     bool              `json:"done"`
}

type AdvancementEntry struct {
	mc.Advancement
	Done     bool                 `json:"done"`
	Criteria map[string]time.Time `json:"criteria"`
}

var advancementKeyRe = regexp.MustCompile(`minecraft:(adventure|story|end|nether|husbandry).*`)

func HandleGetAdvancements(c *gin.Context) (any, error) {
	uuid := c.Param("uuid")
	if uuid == "" {
		return nil, h.HttpError(http.StatusBadRequest, "缺少玩家UUID参数")
	}

	if err := checkGameStatsPrivacy(c, uuid); err != nil {
		return nil, err
	}

	data, err := os.ReadFile(filepath.Join(playerdata.AdvancementsDir(), uuid+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, h.HttpError(http.StatusNotFound, "未找到该玩家的成就数据")
		}
		return nil, fmt.Errorf("读取成就数据失败: %w", err)
	}

	var rawData map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawData); err != nil {
		return nil, fmt.Errorf("解析成就数据失败: %w", err)
	}

	const timeLayout = "2006-01-02 15:04:05 -0700"

	advancements := mc.Advancements()
	playerAdvs := make(map[string]*AdvancementEntry)

	for key, rawValue := range rawData {
		if !advancementKeyRe.MatchString(key) {
			continue
		}

		var raw rawAchievement
		if err := json.Unmarshal(rawValue, &raw); err != nil {
			continue
		}

		adv, known := advancements[key]
		if !known {
			continue
		}

		criteria := make(map[string]time.Time, len(raw.Criteria))
		for k, v := range raw.Criteria {
			t, err := time.Parse(timeLayout, v)
			if err != nil {
				continue
			}
			criteria[k] = t
		}

		playerAdvs[key] = &AdvancementEntry{
			Advancement: adv,
			Done:        raw.Done,
			Criteria:    criteria,
		}
	}

	result := make([]AdvancementEntry, 0, len(advancements))
	for key, adv := range advancements {
		if existing, ok := playerAdvs[key]; ok {
			result = append(result, *existing)
		} else {
			result = append(result, AdvancementEntry{
				Advancement: adv,
				Done:        false,
				Criteria:    make(map[string]time.Time),
			})
		}
	}

	return result, nil
}
