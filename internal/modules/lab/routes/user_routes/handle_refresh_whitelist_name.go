package user_routes

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/ratelimit"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// whitelistNameRefreshPerMinute 是单个用户每分钟的自助刷新次数上限。
const whitelistNameRefreshPerMinute = 6

var (
	whitelistNameRefreshLimiter = ratelimit.New(whitelistNameRefreshPerMinute)
	// resolvePlayerName 是向 Mojang 查询当前名称的入口，测试可替换。
	resolvePlayerName = whitelist.ResolveName
)

// HandleRefreshWhitelistName 拉取当前用户所绑定 UUID 的当前游戏名并更新白名单。
// 它只能作用于本人绑定的条目，不读写其他白名单行。
func HandleRefreshWhitelistName(c *gin.Context) (any, error) {
	user, exists := context_util.GetUser(c)
	if !exists {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}
	if user.WhitelistUUID == nil {
		return nil, h.HttpError(http.StatusForbidden, "未绑定游戏账号")
	}

	if !whitelistNameRefreshLimiter.Allow(strconv.FormatUint(uint64(user.ID), 10)) {
		return nil, h.HttpError(http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
	}

	entry, err := whitelist.FindActiveByUUID(*user.WhitelistUUID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, h.HttpError(http.StatusNotFound, "该玩家不在白名单中")
		}
		return nil, err
	}

	name, err := resolvePlayerName(c.Request.Context(), entry.UUID)
	if err != nil {
		if errors.Is(err, whitelist.ErrPlayerNotFound) {
			return nil, h.HttpError(http.StatusNotFound, "该玩家不存在")
		}
		return nil, h.HttpError(http.StatusBadGateway, "查询玩家信息失败，请稍后重试")
	}

	if err := whitelist.UpdateName(c.Request.Context(), entry.UUID, name); err != nil {
		return nil, err
	}

	return gin.H{"name": name}, nil
}
