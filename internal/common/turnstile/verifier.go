// Package turnstile 封装 Cloudflare Turnstile 的服务端校验。
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	siteverifyEndpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	maxTokenLength     = 2048
	maxResponseBytes   = 64 << 10
)

var (
	// ErrMissingToken 表示请求没有携带可用的 Turnstile Token。
	ErrMissingToken = errors.New("turnstile token is missing")
	// ErrVerificationFailed 表示 Cloudflare 明确拒绝了 Token。
	ErrVerificationFailed = errors.New("turnstile verification failed")
	// ErrUnavailable 表示 Siteverify 暂时无法完成校验。
	ErrUnavailable = errors.New("turnstile siteverify is unavailable")
)

// Verifier 使用一个 Widget Secret 校验 Turnstile Token。
type Verifier struct {
	secret           string
	allowedHostnames map[string]struct{}
	endpoint         string
	client           *http.Client
}

type siteverifyResponse struct {
	Success    bool     `json:"success"`
	Action     string   `json:"action"`
	Hostname   string   `json:"hostname"`
	ErrorCodes []string `json:"error-codes"`
}

// New 创建 Verifier。allowedHostnames 必须是当前部署环境允许的前端主机名。
func New(secret string, allowedHostnames []string) *Verifier {
	allowed := make(map[string]struct{}, len(allowedHostnames))
	for _, hostname := range allowedHostnames {
		if hostname = strings.TrimSpace(hostname); hostname != "" {
			allowed[hostname] = struct{}{}
		}
	}

	return &Verifier{
		secret:           secret,
		allowedHostnames: allowed,
		endpoint:         siteverifyEndpoint,
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Verify 校验 Token 是否成功、Action 是否匹配，以及页面 Hostname 是否在允许列表中。
func (v *Verifier) Verify(ctx context.Context, token, remoteIP, expectedAction string) error {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxTokenLength || expectedAction == "" {
		return ErrMissingToken
	}
	if v.secret == "" || len(v.allowedHostnames) == 0 {
		return ErrUnavailable
	}

	form := url.Values{}
	form.Set("secret", v.secret)
	form.Set("response", token)
	if remoteIP = strings.TrimSpace(remoteIP); remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := v.client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return ErrUnavailable
	}

	var result siteverifyResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&result); err != nil {
		return ErrUnavailable
	}
	if !result.Success || result.Action != expectedAction {
		return ErrVerificationFailed
	}
	if _, ok := v.allowedHostnames[result.Hostname]; !ok {
		return ErrVerificationFailed
	}

	return nil
}
