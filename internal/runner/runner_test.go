package runner

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestLocalRunCapturesStdoutAndExitCode(t *testing.T) {
	r := Local{}
	res, err := r.Run(context.Background(), os.Args[0], []string{"-test.run=TestHelperProcess", "--", "ok"}, []string{"GO_WANT_HELPER_PROCESS=1"})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "helper-ok") {
		t.Fatalf("Stdout = %q, want contains helper-ok", res.Stdout)
	}
}

func TestLocalRunReturnsNonZeroAsResultNotError(t *testing.T) {
	r := Local{}
	res, err := r.Run(context.Background(), os.Args[0], []string{"-test.run=TestHelperProcess", "--", "fail"}, []string{"GO_WANT_HELPER_PROCESS=1"})
	if err != nil {
		t.Fatalf("non-zero exit must not be an error, got %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", res.ExitCode)
	}
}

func TestLocalRunMissingBinaryIsError(t *testing.T) {
	r := Local{}
	_, err := r.Run(context.Background(), `Z:\no\such\binary.exe`, nil, nil)
	if err == nil {
		t.Fatal("missing binary must return error")
	}
}

func TestLocalInheritReturnsExitError(t *testing.T) {
	r := Local{}
	err := r.Inherit(context.Background(), os.Args[0], []string{"-test.run=TestHelperProcess", "--", "fail"}, []string{"GO_WANT_HELPER_PROCESS=1"})
	if err == nil {
		t.Fatal("Inherit must surface non-zero exit as error")
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" && i+1 < len(args) {
			switch args[i+1] {
			case "ok":
				os.Stdout.WriteString("helper-ok\n")
				os.Exit(0)
			case "fail":
				os.Exit(3)
			}
		}
	}
	os.Exit(2)
}
