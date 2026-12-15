//go:build windows

package runner

import (
	"context"
	"testing"
)

func TestCommandContextHidesConsoleWindow(t *testing.T) {
	cmd := commandContext(context.Background(), "cmd.exe", "/c", "exit", "0")
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr must be configured")
	}
	if !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&0x08000000 == 0 {
		t.Fatalf("console window not hidden: %+v", cmd.SysProcAttr)
	}
}
