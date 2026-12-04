package user_routes

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/store"
	forummodels "github.com/Subilan/go-aliyunmc/internal/modules/forum/models"
	forumservice "github.com/Subilan/go-aliyunmc/internal/modules/forum/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ForumAccount 是当前用户在论坛侧账号状态的返回结构。
type ForumAccount struct {
	HasAccount bool    `json:"has_account"`
	Nickname   *string `json:"nickname"`
	// JoinedAt 是论坛资料创建时间，即首次登录论坛的时间；没有论坛账号时为 null。
	JoinedAt *time.Time `json:"joined_at"`
}

// UpdateForumAccountRequest 是论坛账号修改请求。
// 用 RawMessage 区分「字段缺失」与「显式传 null」。
type UpdateForumAccountRequest struct {
	Nickname json.RawMessage `json:"nickname"`
}

// loadForumAccount 以 forum_profiles 是否存在作为「是否有论坛账号」的唯一判据。
// 这里不能创建资料行：GET 请求不能产生副作用。
func loadForumAccount(userID uint) (ForumAccount, error) {
	var profile forummodels.Profile
	err := store.DB.Where("user_id = ?", userID).First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ForumAccount{HasAccount: false, Nickname: nil}, nil
	}
	if err != nil {
		return ForumAccount{}, err
	}

	return ForumAccount{HasAccount: true, Nickname: profile.Nickname, JoinedAt: &profile.CreatedAt}, nil
}

// HandleGetForumAccount 获取当前用户的论坛账号状态
func HandleGetForumAccount(c *gin.Context) (any, error) {
	userID, ok := context_util.GetUserID(c)
	if !ok {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	return loadForumAccount(userID)
}

// HandleUpdateForumAccount 修改当前用户的论坛账号资料
func HandleUpdateForumAccount(req UpdateForumAccountRequest, c *gin.Context) (any, error) {
	userID, ok := context_util.GetUserID(c)
	if !ok {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	user, ok := context_util.GetUser(c)
	if !ok {
		return nil, h.HttpError(http.StatusUnauthorized, "未登录")
	}

	account, err := loadForumAccount(userID)
	if err != nil {
		return nil, err
	}
	if !account.HasAccount {
		return nil, h.HttpError(http.StatusForbidden, "尚未开通论坛账号，请先前往论坛登录")
	}

	if len(req.Nickname) == 0 {
		return nil, h.HttpError(http.StatusBadRequest, "缺少 nickname 字段")
	}

	var nickname *string
	if string(req.Nickname) != "null" {
		if err := json.Unmarshal(req.Nickname, &nickname); err != nil {
			return nil, h.HttpError(http.StatusBadRequest, "nickname 必须是字符串或 null")
		}
	}

	// 复用论坛侧的资料修改：trim、空串转 null、控制字符与长度校验都在那里。
	if err := forumservice.UpdateProfile(user, forumservice.ProfileUpdate{
		NicknameSet: true,
		Nickname:    nickname,
	}); err != nil {
		return nil, err
	}

	return loadForumAccount(userID)
}
