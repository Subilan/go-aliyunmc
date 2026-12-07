// Package plugin 提供游戏服务器插件读取白名单的 HTTP 接口。
package plugin

import (
	"crypto/sha256"

	"github.com/Subilan/go-aliyunmc/internal/common/config"
	"github.com/Subilan/go-aliyunmc/internal/common/ratelimit"

	"github.com/gin-gonic/gin"
)

// Prefix 是插件 API 的模块前缀。
const Prefix = "/plugin-v1"

// pluginRuntime 是插件模块的进程内运行状态。
type pluginRuntime struct {
	tokenHash [32]byte
	limiter   *ratelimit.Limiter
}

var globalRuntime *pluginRuntime

// MustInitialize 初始化插件模块；未启用时不做任何事。
func MustInitialize() {
	cfg := config.Get().Plugin
	if !cfg.Enabled {
		return
	}

	globalRuntime = &pluginRuntime{
		tokenHash: sha256.Sum256([]byte(cfg.Token)),
		limiter:   ratelimit.New(cfg.RateLimitPerMinute),
	}
}

// Bind 注册插件路由；未启用时不注册任何路由。
func Bind(engine *gin.Engine) {
	if !config.Get().Plugin.Enabled || globalRuntime == nil {
		return
	}

	rt := globalRuntime
	router := engine.Group(Prefix)
	router.Use(RateLimit(rt))
	router.Use(RequireToken(rt))
	router.GET("/whitelist", handleWhitelist)
	router.POST("/player-events", handlePlayerEvents)
}
