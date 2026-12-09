package server_routes

import (
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/dao"

	"github.com/gin-gonic/gin"
)

const gameStatsPrivateReason = "该玩家已将统计页面设为私密"

// checkGameStatsPrivacy 只允许玩家本人查看已设为私密的统计数据。
func checkGameStatsPrivacy(c *gin.Context, uuid string) error {
	var owner models.User
	if err := store.DB.Where("whitelist_uuid = ?", uuid).First(&owner).Error; err != nil {
		return nil
	}

	currentUser, ok := context_util.GetUser(c)
	if !ok || currentUser == nil || currentUser.ID == owner.ID {
		return nil
	}

	prefs, err := dao.GetUserPreferences(owner.ID)
	if err != nil || !prefs.DisallowPublicGameStats {
		return nil
	}

	return h.HttpError(http.StatusForbidden, gameStatsPrivateReason)
}
