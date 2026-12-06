package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/Subilan/go-aliyunmc/internal/common/h"
	"github.com/Subilan/go-aliyunmc/internal/common/log_util"
	"github.com/Subilan/go-aliyunmc/internal/modules/lab/whitelist"

	"github.com/gin-gonic/gin"
)

type whitelistResponse struct {
	Entries []whitelist.Entry `json:"entries"`
}

// handleWhitelist 返回全部启用的白名单条目。ETag 由条目内容决定，
// 插件用 If-None-Match 轮询时，无变化返回 304。
func handleWhitelist(c *gin.Context) {
	entries, err := whitelist.ActiveList()
	if err != nil {
		log_util.Error("读取插件白名单失败: %v", err)
		c.JSON(http.StatusInternalServerError, h.DetailsF("服务器内部错误"))
		return
	}

	etag := whitelistETag(entries)
	c.Header("ETag", etag)
	c.Header("Cache-Control", "no-store")
	c.Header("Vary", "Authorization")

	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	c.JSON(http.StatusOK, h.Data(whitelistResponse{Entries: entries}))
}

// whitelistETag 对按名称排序的 uuid/name 序列做 SHA-256。
func whitelistETag(entries []whitelist.Entry) string {
	h := sha256.New()
	for _, entry := range entries {
		h.Write([]byte(entry.UUID))
		h.Write([]byte{'\n'})
		h.Write([]byte(entry.Name))
		h.Write([]byte{'\n'})
	}
	return `"` + hex.EncodeToString(h.Sum(nil)) + `"`
}

// etagMatches 支持逗号分隔的多个候选与弱校验前缀。
func etagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		if strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}
