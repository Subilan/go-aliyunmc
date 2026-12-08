package mid

import (
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/session_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"

	"github.com/gin-gonic/gin"
)

// Auth 认证中间件，用于检查用户是否已登录。
// manager 决定从哪个模块的 session cookie 中读取登录态。
func Auth(manager *session_util.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 从session中获取用户信息
		userID, exists := manager.GetUserID(c)
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
			c.Abort()
			return
		}

		// 根据用户ID获取用户信息
		var user models.User
		if err := store.DB.First(&user, userID).Error; err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "用户不存在"})
			c.Abort()
			return
		}

		if user.Banned {
			// 封禁即失效登录态：先销毁 session，避免出现“被封禁且无法登出”的状态。
			_ = manager.Destroy(c)
			c.JSON(http.StatusForbidden, gin.H{"error": "账号已被封禁"})
			c.Abort()
			return
		}

		// 将用户信息存储到context中
		c.Set("user", &user)
		c.Set("user_id", userID)

		c.Next()
	}
}
