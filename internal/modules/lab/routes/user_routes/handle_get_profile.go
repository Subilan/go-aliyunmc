package user_routes

import (
	"fmt"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
)

// profileResponse 在用户基础信息上附带绑定的当前游戏名。名称只用于展示，
// UUID 仍是绑定关系的唯一标识。
type profileResponse struct {
	*models.User
	WhitelistName string `json:"whitelist_name,omitempty"`
}

// HandleGetProfile 获取用户个人信息
func HandleGetProfile(c *gin.Context) (any, error) {
	// 从context中获取用户信息
	user, exists := context_util.GetUser(c)

	if !exists {
		return nil, fmt.Errorf("用户信息不存在")
	}

	response := profileResponse{User: user}
	if user.WhitelistUUID != nil {
		response.WhitelistName = whitelist.LookupName(*user.WhitelistUUID)
	}

	return response, nil
}
