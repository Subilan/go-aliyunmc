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

// resolvePlayerUUID 是绑定时的 Mojang 解析入口，测试可替换。
var resolvePlayerUUID = whitelist.ResolveUUID

type bindWhitelistRequest struct {
	Name string `json:"name" binding:"required"`
}

// HandleBindWhitelist 把当前用户的游戏名解析为 UUID，再按 UUID 在白名单表中
// 查找启用条目并绑定。表里的 name 是会过期的快照，不参与身份解析。
func HandleBindWhitelist(req bindWhitelistRequest, c *gin.Context) (any, error) {
	name, ok := whitelist.NormalizeName(req.Name)
	if !ok {
		return nil, h.HttpError(http.StatusBadRequest, whitelist.ErrInvalidName.Error())
	}

	gameUUID, _, err := resolvePlayerUUID(c.Request.Context(), name)
	if err != nil {
		if errors.Is(err, whitelist.ErrPlayerNotFound) {
			return nil, h.HttpError(http.StatusNotFound, "该玩家不存在")
		}
		return nil, h.HttpError(http.StatusBadGateway, "查询玩家信息失败，请稍后重试")
	}

	entry, err := whitelist.FindActiveByUUID(gameUUID)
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
