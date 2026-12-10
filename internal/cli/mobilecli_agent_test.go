package cli

import (
	"errors"
	"testing"

	"github.com/peuf0u/simsquad/internal/util"
)

func TestMobilecliFailure(t *testing.T) {
	cases := []struct {
		name string
		r    util.RunResult
		err  error
		want string
	}{
		{"json error", util.RunResult{Code: 1, Stdout: "{\n  \"status\": \"error\",\n  \"error\": \"device not found: X\"\n}\n"}, nil, "device not found: X"},
		{"plain stderr", util.RunResult{Code: 1, Stderr: "boom\nmore"}, nil, "boom"},
		{"nothing", util.RunResult{Code: 2}, nil, "exit 2, no output"},
		{"run error", util.RunResult{Code: -1}, errors.New("context deadline exceeded"), "context deadline exceeded"},
	}
	for _, c := range cases {
		if got := mobilecliFailure(c.r, c.err); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
