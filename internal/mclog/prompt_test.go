package mclog

import "testing"

func TestStripPrompt(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "Paper JLine 提示符与空格擦除",
			in:   "> \r  \r[01:40:40 INFO]: Done (4.989s)! For help, type \"help\"",
			want: "[01:40:40 INFO]: Done (4.989s)! For help, type \"help\"",
		},
		{
			name: "仅提示符加回车",
			in:   ">\r[x] y",
			want: "[x] y",
		},
		{
			name: "仅空白加回车",
			in:   "   \r[x] y",
			want: "[x] y",
		},
		{
			name: "回车前不是提示符时原样保留",
			in:   "[x] a\rb",
			want: "[x] a\rb",
		},
		{
			name: "无回车符的命令回显原样保留",
			in:   "> say hi",
			want: "> say hi",
		},
		{
			name: "普通日志行原样保留",
			in:   "plain",
			want: "plain",
		},
		{
			name: "Velocity 给 WARN 行上色",
			in:   "\x1b[33;1m[18:24:41 WARN]: Player info forwarding is disabled!",
			want: "[18:24:41 WARN]: Player info forwarding is disabled!",
		},
		{
			name: "复位码落在下一行开头",
			in:   "\x1b[m[18:24:41 INFO]: Loading localizations...",
			want: "[18:24:41 INFO]: Loading localizations...",
		},
		{
			name: "复位码后面还有提示符",
			in:   "\x1b[m> \r  \r[18:24:42 INFO]: Done (1.3s)!",
			want: "[18:24:42 INFO]: Done (1.3s)!",
		},
		{
			name: "§ 格式码原样保留",
			in:   "\x1b[0;33m[20:15:03 INFO]: §e小明 joined the game\x1b[m",
			want: "[20:15:03 INFO]: §e小明 joined the game",
		},
		{
			name: "空串",
			in:   "",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripPrompt(tc.in); got != tc.want {
				t.Fatalf("StripPrompt(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
