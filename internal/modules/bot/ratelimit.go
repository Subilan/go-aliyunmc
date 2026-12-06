package bot

import (
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/h"

	"github.com/gin-gonic/gin"
)

// RateLimit 按来源地址限流。
func RateLimit(rt *botRuntime) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !rt.limiter.Allow(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, h.DetailsF("请求过于频繁，请稍后再试"))
			return
		}
		c.Next()
	}
}
