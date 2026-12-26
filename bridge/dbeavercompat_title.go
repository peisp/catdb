package bridge

import "strings"

// authDialogTitle builds the title the external launcher matches exactly for
// the Win32 authentication dialog (-nl sets locale). The zh form is U+0027
// quote + name + U+0027 + one ASCII space + 身份验证.
func authDialogTitle(name, locale string) string {
	if isZhLocale(locale) {
		return "'" + name + "' 身份验证"
	}
	return "Authentication for '" + name + "'"
}

// isZhLocale matches the -nl values DBeaver accepts for Chinese: zh, zh_CN,
// zh-CN, any case.
func isZhLocale(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}
