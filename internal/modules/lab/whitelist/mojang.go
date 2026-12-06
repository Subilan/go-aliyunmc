package whitelist

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	mojangProfileURL = "https://api.mojang.com/users/profiles/minecraft/"
	mojangTimeout    = 6 * time.Second
)

var mojangClient = &http.Client{Timeout: mojangTimeout}

// ResolveUUID 按游戏名向 Mojang 查询 UUID，同时返回账号当前名称。
// 名称不存在返回 ErrPlayerNotFound。
func ResolveUUID(ctx context.Context, name string) (uuid string, canonicalName string, err error) {
	ctx, cancel := context.WithTimeout(ctx, mojangTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, mojangProfileURL+url.PathEscape(name), nil,
	)
	if err != nil {
		return "", "", fmt.Errorf("查询 Mojang 失败: %w", err)
	}

	resp, err := mojangClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("查询 Mojang 失败: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return "", "", ErrPlayerNotFound
	case http.StatusOK:
	default:
		return "", "", fmt.Errorf("查询 Mojang 失败: 状态码 %d", resp.StatusCode)
	}

	var profile struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&profile); err != nil {
		return "", "", fmt.Errorf("解析 Mojang 响应失败: %w", err)
	}

	normalized, ok := NormalizeUUID(profile.ID)
	if !ok {
		return "", "", fmt.Errorf("Mojang 返回了无效的 UUID: %q", profile.ID)
	}

	return normalized, profile.Name, nil
}
