package whitelist

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const mojangTimeout = 6 * time.Second

// Mojang 端点放在变量里，便于测试用 httptest 替换。
var (
	mojangProfileURL = "https://api.mojang.com/users/profiles/minecraft/"
	mojangSessionURL = "https://sessionserver.mojang.com/session/minecraft/profile/"
	mojangClient     = &http.Client{Timeout: mojangTimeout}
)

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

// ResolveName 按 UUID 向 Mojang 查询账号当前名称。UUID 不存在返回 ErrPlayerNotFound。
func ResolveName(ctx context.Context, uuid string) (string, error) {
	normalized, ok := NormalizeUUID(uuid)
	if !ok {
		return "", ErrInvalidUUID
	}

	ctx, cancel := context.WithTimeout(ctx, mojangTimeout)
	defer cancel()

	// session server 只接受不带连字符的 32 位 UUID。
	plainUUID := strings.ReplaceAll(normalized, "-", "")
	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, mojangSessionURL+url.PathEscape(plainUUID), nil,
	)
	if err != nil {
		return "", fmt.Errorf("查询 Mojang 失败: %w", err)
	}

	resp, err := mojangClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("查询 Mojang 失败: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return "", ErrPlayerNotFound
	case http.StatusOK:
	default:
		return "", fmt.Errorf("查询 Mojang 失败: 状态码 %d", resp.StatusCode)
	}

	var profile struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&profile); err != nil {
		return "", fmt.Errorf("解析 Mojang 响应失败: %w", err)
	}

	profileUUID, ok := NormalizeUUID(profile.ID)
	if !ok || profileUUID != normalized {
		return "", fmt.Errorf("Mojang 返回了不匹配的 UUID: %q", profile.ID)
	}

	name, ok := NormalizeName(profile.Name)
	if !ok {
		return "", fmt.Errorf("Mojang 返回了无效的游戏名: %q", profile.Name)
	}

	return name, nil
}
