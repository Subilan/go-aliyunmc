package server_routes

import (
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/dao"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/playerdata"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
)

type PlayerListEntry struct {
	UUID                    string `json:"uuid"`
	Name                    string `json:"name"`
	DisallowPublicGameStats bool   `json:"disallow_public_game_stats"`
	HasData                 bool   `json:"has_data"`
}

func HandleGetPlayerList(c *gin.Context) (any, error) {
	entries, err := whitelist.ActiveEntries()
	if err != nil {
		return nil, err
	}

	uuids := make([]string, len(entries))
	for i, entry := range entries {
		uuids[i] = entry.UUID
	}

	var users []models.User
	if len(uuids) > 0 {
		store.DB.Where("whitelist_uuid IN ?", uuids).Find(&users)
	}

	disallowMap := make(map[string]bool, len(users))
	for _, user := range users {
		prefs, err := dao.GetUserPreferences(user.ID)
		disallowMap[*user.WhitelistUUID] = err == nil && prefs.DisallowPublicGameStats
	}

	statsUUIDs, err := playerdata.ListPlayerUUIDs()
	hasDataSet := make(map[string]bool, len(statsUUIDs))
	if err == nil {
		for _, uid := range statsUUIDs {
			hasDataSet[uid] = true
		}
	}

	result := make([]PlayerListEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, PlayerListEntry{
			UUID:                    entry.UUID,
			Name:                    entry.Name,
			DisallowPublicGameStats: disallowMap[entry.UUID],
			HasData:                 hasDataSet[entry.UUID],
		})
	}

	return result, nil
}
