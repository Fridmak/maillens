package main

import "testing"

func TestFocusTargetAcceptsOnlyLoopback(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "loopback url",
			args: []string{"maillens://open?url=http%3A%2F%2F127.0.0.1%3A47821%2F"},
			want: "http://127.0.0.1:47821/",
		},
		{
			name: "external url is ignored",
			args: []string{"maillens://open?url=https%3A%2F%2Fexample.com%2F"},
			want: "",
		},
		{
			name: "plain argument is ignored",
			args: []string{"https://example.com/"},
			want: "",
		},
		{
			name: "first loopback wins",
			args: []string{
				"maillens://open?url=http%3A%2F%2Flocalhost%3A47821%2F",
				"maillens://open?url=http%3A%2F%2F127.0.0.1%3A50000%2F",
			},
			want: "http://localhost:47821/",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := focusTarget(test.args); got != test.want {
				t.Fatalf("focusTarget = %q, want %q", got, test.want)
			}
		})
	}
}
