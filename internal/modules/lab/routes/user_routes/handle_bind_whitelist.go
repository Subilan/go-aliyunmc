package user_routes

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type bindWhitelistRequest struct {
	Name string `json:"name" binding:"required"`
}

// HandleBindWhitelist 按游戏名在白名单表中查找启用条目并绑定到当前用户。
func HandleBindWhitelist(req bindWhitelistRequest, c *gin.Context) (any, error) {
	entry, err := whitelist.FindActiveByName(req.Name)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, h.HttpError(http.StatusNotFound, "该玩家不在白名单中")
		}
		return nil, err
	}

	user, exists := context_util.GetUser(c)
	if !exists {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	user.WhitelistUUID = &entry.UUID

	if err := store.DB.Save(user).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, h.HttpError(http.StatusConflict, "该游戏名已被绑定")
		}
		return nil, err
	}

	return nil, nil
}
