package main

import (
	"regexp"
	"strings"
)

// Only apply these patterns to visible text before persisting it. Do not use
// this as a substitute for excluding credentials and raw tool events at input.
const relayHidden = "[已隐藏]"

const relayKey = `(?:(?:\b|_)(?:` +
	`pass(?:word|wd|phrase)?|pwd|pin|otp|totp|(?:sms|verification|verify|auth|security|login|one[-_]?time)[-_ ]?code|` +
	`(?:x[-_])?(?:api|access|secret|private|client|encryption)[-_ ]?key(?:[-_]?id)?|(?:app|client|api|access[-_]?key|webhook)[-_ ]?secret|secret|` +
	`(?:x[-_])?(?:(?:access|refresh|id|auth|api|session|csrf|xsrf|security|bearer)[-_ ]?)?token|(?:proxy[-_])?authorization|` +
	`(?:set-)?cookie|session[-_]?id|jsessionid|phpsessid|cvv2?|cvc2?|card[-_ ]?(?:no|number)|mobile|phone|x-amz-signature|signature|sign)|` +
	`密码|口令|密钥|秘钥|验证码|校验码|动态码|授权码|令牌|银行卡号|信用卡号|卡号|安全码|手机号(?:码)?|身份证号(?:码)?)`

const relayAssign = `["']?[ \t]*(?:[:：=]|[是为][：:]?)[ \t]*`

var (
	relayPEM      = regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----.*?(?:-----END (?:[A-Z0-9 ]+ )?PRIVATE KEY-----|\z)`)
	relayUserInfo = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.\-]{1,25}://)[^\s/?#]+@`)
	// In a raw Cookie header every semicolon-delimited pair is sensitive.
	// Quoted JSON header fields are handled by relayField below.
	relayCookie = regexp.MustCompile(`(?i)(\b(?:set-)?cookie[ \t]*[:：][ \t]*)[^\r\n]+`)
	relayQuery  = regexp.MustCompile(`(?i)([?&#](?:` + relayKey + `|key|code|sig|ticket|auth|password_reset_token|x-goog-signature)=)[^&#\s"'<>]+`)
	// Preserve delimiters so a second field on the same line is still found.
	// Quoted values may contain escaped quotes or whitespace.
	relayField = regexp.MustCompile(`(?im)(` + relayKey + relayAssign + `|--` + relayKey + `[ \t]+` +
		`)(?:(")(?:[^"\\\r\n]|\\.)*("|\r?$)|(')(?:[^'\\\r\n]|\\.)*('|\r?$)|(?:bearer[ \t]+|basic[ \t]+)?(?:\[已隐藏\]|[^[:space:]&,，;；。"'<>}\]]+))`)
	relayCode   = regexp.MustCompile(`(?i)((?:验证码|校验码|动态码|安全码|\botp\b)[ \t]*)[0-9]{3,10}\b`)
	relayBearer = regexp.MustCompile(`(?i)(\bbearer[ \t]+)[a-z0-9._~+/=\-]{6,}`)
	relayToken  = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_\-]{12,}|(?:gh[pousr]_|github_pat_|xox[baprs]-)[A-Za-z0-9_\-]{12,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[A-Za-z0-9_\-]{30,}|eyJ[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]{5,}\.[A-Za-z0-9_\-]{5,})`)
	relayNumber = regexp.MustCompile(`\b(?:(?:86[ \-]?)?1[3-9][0-9][ \-]?[0-9]{4}[ \-]?[0-9]{4}|[0-9]{13,19}|[0-9]{4}[ \-][0-9]{4}[ \-][0-9]{4}[ \-][0-9]{1,4}(?:[ \-][0-9]{1,3})?|[0-9]{4}[ \-][0-9]{6}[ \-][0-9]{5})\b`)
)

// redact is intentionally stateless. All patterns are compiled once and use
// Go's linear-time regexp engine, including for truncated inputs.
func redact(s string) string {
	if s == "" {
		return s
	}
	if strings.Contains(s, "PRIVATE KEY-----") {
		s = relayPEM.ReplaceAllString(s, relayHidden)
	}
	if strings.Contains(s, "://") {
		s = relayUserInfo.ReplaceAllString(s, "${1}"+relayHidden+"@")
	}
	if strings.ContainsAny(s, "?&#") {
		s = relayQuery.ReplaceAllString(s, "${1}"+relayHidden)
	}
	if strings.ContainsAny(s, ":：") {
		s = relayCookie.ReplaceAllString(s, "${1}"+relayHidden)
	}
	if strings.ContainsAny(s, ":：=是为") || strings.Contains(s, "--") {
		s = relayField.ReplaceAllString(s, "${1}${2}${4}"+relayHidden+"${3}${5}")
	}
	if strings.ContainsAny(s, "码oO") && strings.ContainsAny(s, "0123456789") {
		s = relayCode.ReplaceAllString(s, "${1}"+relayHidden)
	}
	if strings.ContainsAny(s, "bB") {
		s = relayBearer.ReplaceAllString(s, "${1}"+relayHidden)
	}
	if strings.ContainsAny(s, "-_A.e") {
		s = relayToken.ReplaceAllString(s, relayHidden)
	}
	if len(s) >= 11 && strings.ContainsAny(s, "0123456789") {
		s = relayNumber.ReplaceAllString(s, relayHidden)
	}
	return s
}
