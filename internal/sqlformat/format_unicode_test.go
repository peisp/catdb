package sqlformat

import (
	"testing"
	"unicode/utf8"
)

func TestFormatKeepsNonASCII(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{
			name: "full-width semicolon",
			in:   "INSERT INTO `didida`.`apps` (`app_id`) VALUES ('111')；",
			want: "INSERT INTO `didida`.`apps`(`app_id`)\nVALUES ('111') ；",
		},
		{
			name: "chinese identifiers and literal",
			in:   "select 名字 as 姓名 from 用户 where 备注='中文；测试' order by 姓名",
			want: "SELECT 名字 AS 姓名\nFROM 用户\nWHERE 备注 = '中文；测试'\nORDER BY 姓名",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Format(tc.in)
			if got != tc.want {
				t.Fatalf("Format:\n got: %q\nwant: %q", got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("Format returned invalid UTF-8: % x", []byte(got))
			}
		})
	}
}

func TestFormatReturnsValidUTF8ForInvalidInput(t *testing.T) {
	got := Format("select '\xff'")
	if !utf8.ValidString(got) {
		t.Fatalf("Format returned invalid UTF-8: % x", []byte(got))
	}
}
