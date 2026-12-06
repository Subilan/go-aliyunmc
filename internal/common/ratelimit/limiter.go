// Package ratelimit 提供按来源地址的进程内限流。
package ratelimit

import (
	"time"

	"github.com/jellydator/ttlcache/v3"
	"golang.org/x/time/rate"
)

const (
	limiterTTL      = 10 * time.Minute
	limiterCapacity = 16
)

// Limiter 按 key（通常是来源 IP）限制每分钟请求数。
type Limiter struct {
	perMinute int
	limiters  *ttlcache.Cache[string, *rate.Limiter]
}

// New 创建一个每分钟允许 perMinute 次请求的限流器；perMinute 为 0 表示不限制。
func New(perMinute int) *Limiter {
	limiters := ttlcache.New(
		ttlcache.WithTTL[string, *rate.Limiter](limiterTTL),
		ttlcache.WithCapacity[string, *rate.Limiter](limiterCapacity),
	)
	go limiters.Start()

	return &Limiter{perMinute: perMinute, limiters: limiters}
}

// Allow 判断 key 当前是否还有配额。
func (l *Limiter) Allow(key string) bool {
	if l == nil || l.perMinute <= 0 {
		return true
	}

	if item := l.limiters.Get(key); item != nil {
		return item.Value().Allow()
	}

	limiter := rate.NewLimiter(rate.Limit(float64(l.perMinute)/60.0), l.perMinute)
	l.limiters.Set(key, limiter, ttlcache.DefaultTTL)
	return limiter.Allow()
}

// Stop 停止后台清理协程，供测试使用。
func (l *Limiter) Stop() {
	if l == nil {
		return
	}
	l.limiters.Stop()
}
