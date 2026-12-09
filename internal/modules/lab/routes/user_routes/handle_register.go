package user_routes

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/perm_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/common/turnstile"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	validUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{4,12}$`)
	hasLetterPattern     = regexp.MustCompile(`[A-Za-z]`)
	hasDigitPattern      = regexp.MustCompile(`[0-9]`)
)

// HandleRegister 用户注册处理函数
func HandleRegister(req RegisterRequest, c *gin.Context) (any, error) {
	if err := turnstile.VerifyRequest(c, req.CFTurnstileResponse, "register"); err != nil {
		return nil, err
	}

	if err := validatePasswordFormat(req.Password); err != nil {
		return nil, err
	}
	return createUser(req.Username, req.Password, perm_util.RoleBasic)
}

// validatePasswordFormat 校验自助注册的密码格式。
// 管理员手动创建用户（HandleCreateUser）不调用它，以便设置便于记忆的临时测试密码。
func validatePasswordFormat(password string) error {
	if len(password) < 8 || len(password) > 20 ||
		!hasLetterPattern.MatchString(password) ||
		!hasDigitPattern.MatchString(password) {
		return h.HttpError(http.StatusBadRequest, "密码长度需为 8~20 个字符，且必须包含英文字母和数字")
	}
	return nil
}

func createUser(username, password string, role perm_util.Role) (*models.User, error) {
	if !validUsernamePattern.MatchString(username) {
		return nil, h.HttpError(http.StatusBadRequest, "用户名需为 4~12 个字符，且只能包含英文字母、数字和下划线")
	}
	if password == "" {
		return nil, h.HttpError(http.StatusBadRequest, "密码不能为空")
	}

	// 检查用户名是否已存在。用 Unscoped 连软删除的行一起算，
	// 注销后的用户名不允许被重新注册。
	var existingUser models.User
	err := store.DB.Unscoped().Where("username = ?", username).First(&existingUser).Error
	if err == nil {
		return nil, h.HttpError(http.StatusConflict, "用户名已被使用")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		// 管理员创建用户时不限制密码长度，超长密码在这里转为 400，而不是 500。
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return nil, h.HttpError(http.StatusBadRequest, "密码过长")
		}
		return nil, err
	}

	// 创建用户
	user := models.User{
		Username:     username,
		PasswordHash: string(hashedPassword),
		Role:         role,
	}

	if err := store.DB.Create(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, h.HttpError(http.StatusConflict, "用户名已被使用")
		}
		return nil, err
	}

	return &user, nil
}
