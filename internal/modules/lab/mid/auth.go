package mid

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	commonmid "github.com/Subilan/go-aliyunmc/internal/common/mid"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/session"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Auth 认证中间件，使用 lab 专属的 session cookie。
func Auth() gin.HandlerFunc {
	return commonmid.Auth(session.Manager)
}

// OptionalAuth 尝试解析 lab 登录态，游客继续访问。
// session 指向的用户不存在时清除登录态；已封禁账号清除登录态并直接 403。
func OptionalAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := optionalSessionUser(c)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, h.DetailsF("读取用户失败"))
			return
		}
		if user == nil {
			c.Next()
			return
		}
		if user.Banned {
			// 封禁即失效登录态：销毁 session 后本次仍返回 403，
			// 后续请求按游客处理，可正常填写公开问卷。
			_ = session.Manager.Destroy(c)
			c.AbortWithStatusJSON(http.StatusForbidden, h.DetailsF("账号已被封禁"))
			return
		}

		c.Set(context_util.UserKey, user)
		c.Set(context_util.UserIdKey, user.ID)
		c.Next()
	}
}

// optionalSessionUser 读取 session 中的用户；未登录或用户已删除时返回 nil。
func optionalSessionUser(c *gin.Context) (*models.User, error) {
	userID, ok := session.Manager.GetUserID(c)
	if !ok {
		return nil, nil
	}

	var user models.User
	err := store.DB.First(&user, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = session.Manager.Destroy(c)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}
