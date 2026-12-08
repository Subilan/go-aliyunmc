package ip_util

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "IPv4", raw: "192.0.2.1", want: "192.0.2.1"},
		{name: "首尾空白", raw: " 192.0.2.1 ", want: "192.0.2.1"},
		{name: "IPv4 带端口", raw: "192.0.2.1:8080", want: "192.0.2.1"},
		{name: "IPv6 带端口", raw: "[2001:db8::1]:443", want: "2001:db8::1"},
		{name: "IPv6 零压缩", raw: "2001:0db8:0000:0000:0000:0000:0000:0001", want: "2001:db8::1"},
		{name: "IPv4-mapped IPv6", raw: "::ffff:192.0.2.1", want: "192.0.2.1"},
		{name: "IPv4-mapped IPv6 十六进制", raw: "::ffff:c000:201", want: "192.0.2.1"},
		{name: "IPv6 zone", raw: "fe80::1%eth0", want: "fe80::1"},
		{name: "IPv6 zone 带端口", raw: "[fe80::1%eth0]:80", want: "fe80::1"},
		{name: "IPv6 回环", raw: "::1", want: "::1"},
		{name: "空字符串", raw: "", want: ""},
		{name: "非法 IP", raw: "not-an-ip", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Normalize(tc.raw); got != tc.want {
				t.Fatalf("Normalize(%q) = %q，期望 %q", tc.raw, got, tc.want)
			}
		})
	}
}
