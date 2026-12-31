package main

import (
	"strings"
	"testing"
)

func TestRelayRedaction(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"json", `{"password": "test\" only", "API_KEY":"sample","ok":true,"OTP":123456}`,
			`{"password": "[已隐藏]", "API_KEY":"[已隐藏]","ok":true,"OTP":[已隐藏]}`},
		{"Chinese", "临时密码是演示甲，验证码：000000。登录令牌为示例，继续。",
			"临时密码是[已隐藏]，验证码：[已隐藏]。登录令牌为[已隐藏]，继续。"},
		{"codes", "验证码 000000，校验码为：0000，OTP 000000，动态码000000。",
			"验证码 [已隐藏]，校验码为：[已隐藏]，OTP [已隐藏]，动态码[已隐藏]。"},
		{"env-and-flags", `DEMO_API_KEY=example run --password "testing only" --dry-run`,
			`DEMO_API_KEY=[已隐藏] run --password "[已隐藏]" --dry-run`},
		{"truncated-field", "password=\"test only\r\nnext=test", "password=\"[已隐藏]\r\nnext=test"},
		{"headers", "Authorization: Bearer demo-only\r\nCookie: auth=sample; session=x\nSet-Cookie: foo=example; HttpOnly\nend",
			"Authorization: [已隐藏]\r\nCookie: [已隐藏]\nSet-Cookie: [已隐藏]\nend"},
		{"multiple", "user=demo password='a b' next=yes; pwd=dummy, token=placeholder&state=ok",
			"user=demo password='[已隐藏]' next=yes; pwd=[已隐藏], token=[已隐藏]&state=ok"},
		{"single-line-headers", `{"Cookie":"one=test; two=example", "Authorization":"Basic DEMO", "port":1234}`,
			`{"Cookie":"[已隐藏]", "Authorization":"[已隐藏]", "port":1234}`},
		{"url", "https://test-user:dummy@example.invalid:8443/page?code=test&a=1&access_token=dummy#anchor",
			"https://[已隐藏]@example.invalid:8443/page?code=[已隐藏]&a=1&access_token=[已隐藏]#anchor"},
		{"private-key", "before\n-----BEGIN RSA PRIVATE KEY-----\nDEMO\n-----END RSA PRIVATE KEY-----\nafter",
			"before\n[已隐藏]\nafter"},
		{"truncated-key", "-----BEGIN PRIVATE KEY-----\nSAMPLE", "[已隐藏]"},
		{"bare", "sk-FAKE-FOR-UNIT-TESTS ghp_MADE_UP_TEST_DATA Bearer only-a-test", "[已隐藏] [已隐藏] Bearer [已隐藏]"},
		{"phone", "呼叫 13800000000，或 +86 139-0000-0000。", "呼叫 [已隐藏]，或 +[已隐藏]。"},
		{"cards", "演示 0000 0000 0000 0000，0000000000000000。", "演示 [已隐藏]，[已隐藏]。"},
		{"normal", "2026-12-30 12:34:56 回归 200 条，API 路径 /password/reset，版本 5.14.2，token 消耗 1400。",
			"2026-12-30 12:34:56 回归 200 条，API 路径 /password/reset，版本 5.14.2，token 消耗 1400。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := redact(tc.input); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if got := redact(tc.want); got != tc.want {
				t.Errorf("not idempotent: %q", got)
			}
		})
	}
}

func BenchmarkRelayRedact(b *testing.B) {
	s := strings.Repeat("用户确认测试结果，待办: 添加样例文件 example.md。账号已脱敏。\n", 1024)
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	for b.Loop() {
		redact(s)
	}
}
