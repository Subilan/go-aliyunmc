package plugin

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"

	"github.com/gin-gonic/gin"
)

// RequireToken 校验 Authorization: Bearer <token>。
// 比较的是两边的 SHA-256，避免按 token 长度或前缀产生时间差；失败不记录 token 本身。
func RequireToken(rt *pluginRuntime) gin.HandlerFunc {
	return func(c *gin.Context) {
		provided, ok := parseBearer(c.GetHeader("Authorization"))
		if !ok {
			rejectToken(c)
			return
		}

		got := sha256.Sum256([]byte(provided))
		if subtle.ConstantTimeCompare(got[:], rt.tokenHash[:]) != 1 {
			rejectToken(c)
			return
		}

		c.Next()
	}
}

func parseBearer(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}

	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func rejectToken(c *gin.Context) {
	log_util.Warn("插件接口拒绝无效 Token: method=%s path=%s client_ip=%s",
		c.Request.Method, c.Request.URL.Path, c.ClientIP())
	c.Header("WWW-Authenticate", `Bearer realm="plugin"`)
	c.AbortWithStatusJSON(http.StatusUnauthorized, h.DetailsF("未授权"))
}

// RateLimit 按来源地址限流。
func RateLimit(rt *pluginRuntime) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !rt.limiter.Allow(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, h.DetailsF("请求过于频繁，请稍后再试"))
			return
		}
		c.Next()
	}
}
