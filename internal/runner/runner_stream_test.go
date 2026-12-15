//go:build windows

package runner

import (
	"context"
	"strings"
	"testing"
)

func TestRunStreamEmitsLinesAndCollectsOutput(t *testing.T) {
	var lines []string
	res, err := (Local{}).RunStream(context.Background(), "cmd.exe", []string{"/c", "echo", "hello-stream"}, nil, func(line string) {
		lines = append(lines, line)
	})
	if err != nil {
		t.Fatalf("RunStream: %v", err)
	}
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "hello-stream") {
		t.Fatalf("result = %+v", res)
	}
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, "\n"), "hello-stream") {
		t.Fatalf("streamed lines = %v", lines)
	}
}
