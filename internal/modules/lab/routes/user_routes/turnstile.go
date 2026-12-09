package user_routes

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/common/turnstile"

	"github.com/gin-gonic/gin"
)

// verifyTurnstile 在现有登录/注册处理逻辑之前增加 Turnstile 校验。
func verifyTurnstile(c *gin.Context, token, action string) error {
	cfg := config.Get().Turnstile
	if !cfg.Enabled {
		return nil
	}

	err := turnstile.New(cfg.Secret, cfg.AllowedHostnames).Verify(
		c.Request.Context(),
		token,
		c.ClientIP(),
		action,
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, turnstile.ErrMissingToken):
		return h.HttpError(http.StatusBadRequest, "请完成人机验证")
	case errors.Is(err, turnstile.ErrVerificationFailed):
		return h.HttpError(http.StatusForbidden, "人机验证失败，请刷新后重试")
	default:
		log_util.Error("Turnstile Siteverify 请求失败: %v", err)
		return h.HttpError(http.StatusServiceUnavailable, "人机验证服务暂不可用，请稍后重试")
	}
}
