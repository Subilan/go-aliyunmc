// Package ip_util 提供客户端 IP 的解析与规范化。
package ip_util

import (
	"net"
	"net/netip"
	"strings"
)

// Normalize 把客户端 IP 归一化为 netip 的标准文本形式：
// 去除首尾空白、端口和 IPv6 zone，把 IPv4-mapped IPv6 转成 IPv4，
// 并对 IPv6 做零压缩。无法解析时返回空字符串。
func Normalize(raw string) string {
	addr, ok := Parse(raw)
	if !ok {
		return ""
	}
	return addr.String()
}

// Parse 解析客户端 IP（可带端口或 IPv6 zone），并返回规范化后的地址。
func Parse(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}, false
	}

	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}

	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}

	addr = addr.Unmap()
	if addr.Zone() != "" {
		addr = addr.WithZone("")
	}
	return addr, true
}
