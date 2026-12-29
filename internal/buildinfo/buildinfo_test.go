package buildinfo

import (
	"bytes"
	"testing"
)

func TestPrint(t *testing.T) {
	tests := []struct {
		name string
		info Info
		want string
	}{
		{name: "empty", want: "Build version: N/A\nBuild date: N/A\nBuild commit: N/A\n"},
		{
			name: "full",
			info: Info{Version: "v1.0.0", Date: "2026-12-16T10:00:00Z", Commit: "abc1234"},
			want: "Build version: v1.0.0\nBuild date: 2026-12-16T10:00:00Z\nBuild commit: abc1234\n",
		},
		{name: "partial", info: Info{Version: "v1.0.0"}, want: "Build version: v1.0.0\nBuild date: N/A\nBuild commit: N/A\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			test.info.Print(&output)
			if output.String() != test.want {
				t.Fatalf("Print() = %q, want %q", output.String(), test.want)
			}
		})
	}
}
