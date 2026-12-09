package user_routes

import (
	"errors"
	"net/http"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/session_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/common/turnstile"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/session"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// dummyPasswordHash 在用户不存在时参与一次等价的 bcrypt 比较，减少用户名枚举的时序差异。
var dummyPasswordHash = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")

// HandleLogin 用户登录处理函数
func HandleLogin(req LoginRequest, c *gin.Context) (any, error) {
	if err := turnstile.VerifyRequest(c, req.CFTurnstileResponse, "login"); err != nil {
		return nil, err
	}

	// 检查是否已登录，防止重复登录
	if _, exists := session.Manager.GetUserID(c); exists {
		return nil, h.HttpError(http.StatusBadRequest, "你已经登录了")
	}

	// 查找用户
	// 用户不存在（包括已注销）与密码错误返回同一个错误，避免账号枚举。
	var user models.User
	if err := store.DB.Where("username = ?", req.Username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(req.Password))
			return nil, h.HttpError(http.StatusUnauthorized, "用户名或密码错误")
		}
		return nil, err
	}

	// 检查是否被封禁
	if user.Banned {
		return nil, h.HttpError(http.StatusForbidden, "账号已被封禁")
	}

	// 验证密码
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		return nil, h.HttpError(http.StatusUnauthorized, "用户名或密码错误")
	}

	// 记录一次成功登录
	if err := store.DB.Create(&models.LoginRecord{UserID: user.ID}).Error; err != nil {
		return nil, err
	}

	session.Manager.Set(c, session_util.KeyUserId, user.ID)
	session.Manager.Set(c, session_util.KeyUsername, user.Username)

	if req.Remember {
		session.Manager.SetDeadline(c, 7*24*time.Hour)
	}

	return nil, nil
}
