package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
)

type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type Runner interface {
	Run(ctx context.Context, exe string, args []string, env []string) (Result, error)
	Inherit(ctx context.Context, exe string, args []string, env []string) error
}

type Local struct{}

func commandContext(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	hideWindow(cmd)
	return cmd
}

func (Local) Run(ctx context.Context, exe string, args []string, env []string) (Result, error) {
	cmd := commandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if err == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

type StreamRunner interface {
	RunStream(ctx context.Context, exe string, args []string, env []string, onLine func(string)) (Result, error)
}

type streamLine struct {
	text   string
	stdout bool
}

func scanStream(pipe io.Reader, stdout bool, lines chan<- streamLine, wg *sync.WaitGroup) {
	defer wg.Done()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines <- streamLine{text: scanner.Text(), stdout: stdout}
	}
}

func (Local) RunStream(ctx context.Context, exe string, args []string, env []string, onLine func(string)) (Result, error) {
	cmd := commandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), env...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	var outBuf, errBuf bytes.Buffer
	lines := make(chan streamLine, 64)
	var wg sync.WaitGroup
	wg.Add(2)
	go scanStream(stdout, true, lines, &wg)
	go scanStream(stderr, false, lines, &wg)
	go func() {
		wg.Wait()
		close(lines)
	}()
	for line := range lines {
		if line.stdout {
			outBuf.WriteString(line.text)
			outBuf.WriteByte('\n')
		} else {
			errBuf.WriteString(line.text)
			errBuf.WriteByte('\n')
		}
		if onLine != nil {
			onLine(line.text)
		}
	}
	waitErr := cmd.Wait()
	res := Result{Stdout: outBuf.String(), Stderr: errBuf.String()}
	if waitErr == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, waitErr
}

func (Local) Inherit(ctx context.Context, exe string, args []string, env []string) error {
	cmd := commandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
