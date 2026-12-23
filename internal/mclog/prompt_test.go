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
