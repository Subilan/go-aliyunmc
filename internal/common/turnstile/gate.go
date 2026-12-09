package turnstile

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"

	"github.com/gin-gonic/gin"
)

// VerifyRequest 按当前配置校验请求携带的 Turnstile Token。
// Turnstile 未启用时直接放行；启用时在调用方原有处理逻辑之前执行校验。
func VerifyRequest(c *gin.Context, token, action string) error {
	cfg := config.Get().Turnstile
	if !cfg.Enabled {
		return nil
	}

	err := New(cfg.Secret, cfg.AllowedHostnames).Verify(
		c.Request.Context(),
		token,
		c.ClientIP(),
		action,
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrMissingToken):
		return h.HttpError(http.StatusBadRequest, "请完成人机验证")
	case errors.Is(err, ErrVerificationFailed):
		return h.HttpError(http.StatusForbidden, "人机验证失败，请刷新后重试")
	default:
		log_util.Error("Turnstile Siteverify 请求失败: %v", err)
		return h.HttpError(http.StatusServiceUnavailable, "人机验证服务暂不可用，请稍后重试")
	}
}
