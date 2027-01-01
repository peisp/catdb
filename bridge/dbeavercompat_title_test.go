package bridge

import "testing"

// The Win32 authentication dialog's title is part of the external launcher's
// FindWindow contract (docs/CLI_CON_DESIGN.md §6.1/§6.3): -nl zh* uses the
// quoted Chinese form exactly, every other locale the English one.
func TestAuthDialogTitle(t *testing.T) {
	const name = "prod shop"
	const zh = "'prod shop' 身份验证"
	cases := []struct {
		locale string
		want   string
	}{
		{"zh", zh},
		{"zh_CN", zh},
		{"zh-CN", zh},
		{" ZH_cn ", zh},
		{"en_US", "Authentication for 'prod shop'"},
		{"", "Authentication for 'prod shop'"},
	}
	for _, tc := range cases {
		if got := authDialogTitle(name, tc.locale); got != tc.want {
			t.Errorf("authDialogTitle(%q, %q) = %q, want %q", name, tc.locale, got, tc.want)
		}
	}
}
