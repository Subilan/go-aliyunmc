package whitelist_routes

import (
	"errors"
	"net/http"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/mid"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
)

// Bind 注册白名单管理路由。白名单事实源在服务端数据库，
// 游戏插件通过 /plugin-v1/whitelist 只读接口读取。
func Bind(engine *gin.RouterGroup) {
	group := engine.Group("")
	group.Use(mid.Auth())
	group.Use(mid.Perm())
	{
		group.GET("/whitelist", h.Q(HandleList))
		group.POST("/whitelist", h.B(HandleAdd))
		group.POST("/whitelist/:uuid/enable", h.G(HandleActivate))
		group.DELETE("/whitelist/:uuid", h.G(HandleDeactivate))
	}
}

type listQuery struct {
	Keyword string `form:"keyword"`
	Active  *bool  `form:"active"`
	Limit   int    `form:"limit"`
	Offset  int    `form:"offset"`
}

type listResult struct {
	Items []whitelist.ListedEntry `json:"items"`
	Total int64                   `json:"total"`
}

// HandleList 返回白名单分页列表。
func HandleList(q listQuery, c *gin.Context) (any, error) {
	items, total, err := whitelist.List(whitelist.ListQuery{
		Keyword: q.Keyword,
		Active:  q.Active,
		Limit:   q.Limit,
		Offset:  q.Offset,
	})
	if err != nil {
		return nil, err
	}

	return listResult{Items: items, Total: total}, nil
}

type addRequest struct {
	Name string `json:"name" binding:"required"`
}

// addWhitelist 是测试替换点，生产固定为 whitelist.Add。
var addWhitelist = whitelist.Add

// HandleAdd 新增或重新启用一个白名单条目。UUID 由服务端按名称向 Mojang 解析。
func HandleAdd(req addRequest, c *gin.Context) (any, error) {
	entry, err := addWhitelist(c.Request.Context(), req.Name)
	if err != nil {
		return nil, mapError(err)
	}
	return entry, nil
}

// HandleActivate 按 UUID 重新启用一个已停用的白名单条目。
func HandleActivate(c *gin.Context) (any, error) {
	entry, err := whitelist.Activate(c.Param("uuid"))
	if err != nil {
		return nil, mapError(err)
	}
	return entry, nil
}

// HandleDeactivate 停用一个白名单条目并清除指向它的用户绑定。
func HandleDeactivate(c *gin.Context) (any, error) {
	if err := whitelist.Deactivate(c.Param("uuid")); err != nil {
		return nil, mapError(err)
	}
	return nil, nil
}

// mapError 把白名单包的语义错误映射为 HTTP 状态码；其余错误交给 h 包装器处理。
func mapError(err error) error {
	switch {
	case errors.Is(err, whitelist.ErrInvalidName), errors.Is(err, whitelist.ErrInvalidUUID):
		return h.HttpError(http.StatusBadRequest, err.Error())
	case errors.Is(err, whitelist.ErrPlayerNotFound):
		return h.HttpError(http.StatusNotFound, err.Error())
	default:
		return err
	}
}
