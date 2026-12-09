package user_routes

import (
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mid"

	"github.com/gin-gonic/gin"
)

// RegisterRequest 用户注册请求
type RegisterRequest struct {
	Username            string `json:"username" binding:"required"`
	Password            string `json:"password" binding:"required"`
	CFTurnstileResponse string `json:"cf-turnstile-response"`
}

// LoginRequest 用户登录请求
type LoginRequest struct {
	Username            string `json:"username" binding:"required"`
	Password            string `json:"password" binding:"required"`
	Remember            bool   `json:"remember"`
	CFTurnstileResponse string `json:"cf-turnstile-response"`
}

// Bind 注册用户路由
func Bind(router *gin.RouterGroup) {
	userGroup := router.Group("/user")
	{
		// 公开访问的路由（无需登录）
		userGroup.POST("/register", h.B(HandleRegister))
		userGroup.POST("/login", h.B(HandleLogin))
		// 需要登录的路由
		authorized := userGroup.Group("")
		authorized.Use(mid.Auth())
		authorized.Use(mid.Perm())
		{
			authorized.GET("/profile", h.G(HandleGetProfile))
			authorized.GET("/logout", h.G(HandleLogout))
			authorized.POST("/change-password", h.B(HandleChangePassword))
			authorized.DELETE("", h.G(HandleDeleteSelf))
			authorized.POST("/whitelist/bind", h.B(HandleBindWhitelist))
			authorized.POST("/whitelist/unbind", h.G(HandleUnbindWhitelist))
			authorized.POST("/whitelist/refresh-name", mid.Whitelisted(), h.G(HandleRefreshWhitelistName))
			authorized.GET("/preferences", h.G(HandleGetPreferences))
			authorized.PUT("/preferences", h.B(HandleSetPreferences))
			authorized.GET("/forum-account", h.G(HandleGetForumAccount))
			authorized.PATCH("/forum-account", h.B(HandleUpdateForumAccount))
			authorized.GET("/permissions", h.G(HandleGetPermissions))
			authorized.GET("/chat-token", mid.Whitelisted(), h.G(HandleGetChatToken))
			authorized.GET("/s", h.Q(HandleListUsers))
			authorized.POST("/ban", h.B(HandleBanUser))
			authorized.POST("/unban", h.B(HandleUnbanUser))
			authorized.POST("/create", h.B(HandleCreateUser))
			authorized.POST("/role", h.B(HandleChangeUserRole))
		}
	}
}
