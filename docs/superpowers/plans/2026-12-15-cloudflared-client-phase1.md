# cloudflared 客户端 第一期实现计划（本机能力）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 构建 Windows 桌面客户端第一期：管理本机 cloudflared 隧道（登录、创建、删除、绑定 DNS、启停、日志）、可视化编辑 ingress 规则、生成 SSH 配置与包装脚本，并以 DPAPI 保存 Service Token。

**Architecture:** Wails v3 桌面应用，Go 后端 + 原生 JS 前端。后端不实现隧道协议，所有操作通过调用 `cloudflared-windows-amd64.exe` 完成。执行器接口 `Runner` 为后续远程执行（第二期）预留同一签名。凭据用 DPAPI 加密落盘，包装脚本在子进程内注入环境变量。

**Tech Stack:** Go（与 Wails v3 同版本链，`GOTOOLCHAIN=auto`），Wails v3.1.0，`golang.org/x/sys/windows`（DPAPI 调用 `CryptProtectData` / `CryptUnprotectData`），`gopkg.in/yaml.v3`（ingress 读写），PowerShell 7（包装脚本运行时）。

**Spec:** `docs/superpowers/specs/2026-12-15-cloudflared-client-design.md`

## Global Constraints

- cloudflared 本体固定使用 `cloudflared.exe`（2026.12.0）的副本，不在本项目内编译。客户端启动时探测其路径，路径可在设置中修改。
- Service Token Secret 只能以 DPAPI（当前用户作用域）密文形式落盘；不得出现在 ssh config、日志、界面、命令行参数或环境变量持久化中。
- 生成的 ssh config 片段不含 Secret。
- 包装脚本必须让 cloudflared 直接继承标准输入输出，不经 PowerShell 管道。
- 所有 cloudflared 调用使用参数数组（`exec.Command(name, args...)`），禁止拼接 shell 字符串。
- 界面文字为简体中文。
- 写代码前先写失败的测试，再实现。

## 文件结构（第一期）

```
E:\Agent\cloudflared-client\
├── go.mod
├── main.go                         应用入口，注册服务
├── internal\runner\
│   ├── runner.go                   Runner 接口与本地实现
│   └── runner_test.go
├── internal\cfd\
│   ├── tunnel.go                   隧道子命令封装（list/create/delete/route/run）
│   ├── tunnel_test.go
│   ├── ingress.go                  config.yml 的 ingress 读写与校验
│   └── ingress_test.go
├── internal\secret\
│   ├── dpapi.go                    DPAPI 加解密
│   └── dpapi_test.go
├── internal\sshcfg\
│   ├── sshcfg.go                   ssh config 片段与包装脚本生成
│   └── sshcfg_test.go
├── internal\store\
│   ├── store.go                    %LOCALAPPDATA%\cloudflared-client 下的配置读写
│   └── store_test.go
├── services\
│   ├── tunnel_service.go           暴露给前端的隧道服务
│   ├── ingress_service.go          暴露给前端的 ingress 服务
│   └── credential_service.go       暴露给前端的凭据与 SSH 配置服务
└── frontend\
    ├── index.html
    ├── style.css
    └── app.js
```

每个文件只承担一个职责。`runner` 只负责启动进程，`cfd` 只负责理解 cloudflared 的参数与输出，`secret` 只负责加解密。

---

### Task 1: 初始化 Go 模块与 Wails v3 骨架

**Files:**
- Create: `E:\Agent\cloudflared-client\go.mod`
- Create: `E:\Agent\cloudflared-client\main.go`（由 `wails3 init` 生成后修改）

**Interfaces:**
- Consumes: 无
- Produces: 可编译的空应用，`go build ./...` 通过

- [ ] **Step 1: 安装 wails3 CLI**

Run: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
Expected: `wails3 version` 输出 `v3.1.0`

- [ ] **Step 2: 生成骨架**

Run（在 `E:\Agent` 下执行，生成到 `cloudflared-client` 目录）:
`wails3 init -n cloudflared-client -t vanilla-js -d E:\Agent\cloudflared-client`
Expected: 目录生成 `main.go`、`go.mod`、`frontend/`

- [ ] **Step 3: 确认可编译**

Run: `cd E:\Agent\cloudflared-client && go build ./...`
Expected: 无输出，退出码 0

- [ ] **Step 4: 初始化 git 并首次提交**

Run: `git init && git add . && git commit -m "chore: scaffold wails v3 project"`
Expected: 生成首个提交

---

### Task 2: Runner 接口与本地实现

**Files:**
- Create: `internal/runner/runner.go`
- Test: `internal/runner/runner_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  ```go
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
  func (Local) Run(ctx context.Context, exe string, args []string, env []string) (Result, error)
  func (Local) Inherit(ctx context.Context, exe string, args []string, env []string) error
  ```
  `Run` 捕获输出，用于 cloudflared 管理命令。`Inherit` 直接继承标准输入输出，用于 `access ssh` 这类字节流，不得经过捕获，否则会损坏 SSH 协议。
  `env` 为追加到当前进程环境的 `KEY=VALUE` 列表。`error` 仅表示无法启动进程；非零退出码通过 `Result.ExitCode` 返回，不作为 error。

- [ ] **Step 1: 写失败的测试**

```go
// internal/runner/runner_test.go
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
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/runner/ -v`
Expected: FAIL，报错 `undefined: Local`

- [ ] **Step 3: 写最小实现**

```go
// internal/runner/runner.go
package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
)

type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type Runner interface {
	Run(ctx context.Context, exe string, args []string, env []string) (Result, error)
}

type Local struct{}

func (Local) Run(ctx context.Context, exe string, args []string, env []string) (Result, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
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
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/runner/ -v`
Expected: PASS（3 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/runner && git commit -m "feat(runner): add local process runner"`

---

### Task 3: DPAPI 加解密

**Files:**
- Create: `internal/secret/dpapi.go`
- Test: `internal/secret/dpapi_test.go`

**Interfaces:**
- Consumes: 无
- Produces:
  ```go
  func Protect(plain []byte) ([]byte, error)
  func Unprotect(cipher []byte) ([]byte, error)
  ```
  仅用当前用户作用域（不设 `CRYPTPROTECT_LOCAL_MACHINE`），与 spec 第 5.1 节一致。

- [ ] **Step 1: 写失败的测试**

```go
// internal/secret/dpapi_test.go
//go:build windows

package secret

import (
	"bytes"
	"testing"
)

func TestProtectUnprotectRoundTrip(t *testing.T) {
	plain := []byte("client-secret-value-123")
	enc, err := Protect(plain)
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	if bytes.Contains(enc, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}
	dec, err := Unprotect(enc)
	if err != nil {
		t.Fatalf("Unprotect: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("round trip mismatch: %q", dec)
	}
}

func TestUnprotectRejectsGarbage(t *testing.T) {
	if _, err := Unprotect([]byte("not-a-dpapi-blob")); err == nil {
		t.Fatal("garbage input must return error")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/secret/ -v`
Expected: FAIL，报错 `undefined: Protect`

- [ ] **Step 3: 写最小实现**

```go
// internal/secret/dpapi.go
//go:build windows

package secret

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Protect(plain []byte) ([]byte, error) {
	in := dataBlob(plain)
	var out windows.DataBlob
	if err := windows.CryptProtectData(in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func Unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("empty ciphertext")
	}
	in := dataBlob(cipher)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func takeBlob(b *windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(b.Data))))
	src := unsafe.Slice(b.Data, b.Size)
	dst := make([]byte, len(src))
	copy(dst, src)
	return dst
}

func dataBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}


```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/secret/ -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/secret && git commit -m "feat(secret): add DPAPI protect/unprotect"`

### Task 4: cloudflared 隧道命令封装

**Files:**
- Create: `internal/cfd/tunnel.go`
- Test: `internal/cfd/tunnel_test.go`

**Interfaces:**
- Consumes: `runner.Runner`（Task 2）
- Produces:
  ```go
  type Client struct {
      Exe        string          // cloudflared.exe 绝对路径
      ConfigPath string          // config.yml 路径，可为空
      CertPath   string          // cert.pem 路径，可为空（走 origincert 参数）
      R          runner.Runner
  }
  type TunnelInfo struct {
      ID        string    `json:"id"`
      Name      string    `json:"name"`
      CreatedAt time.Time `json:"createdAt"`
      Conns     []any     `json:"conns"`
  }
  func (c Client) ListTunnels(ctx context.Context) ([]TunnelInfo, error)
  func (c Client) CreateTunnel(ctx context.Context, name string) (TunnelInfo, error)
  func (c Client) DeleteTunnel(ctx context.Context, name string, force bool) error
  func (c Client) RouteDNS(ctx context.Context, tunnel, hostname string, overwrite bool) error
  func (c Client) RunTunnel(ctx context.Context, name string) (runner.Result, error)
  func (c Client) Version(ctx context.Context) (string, error)
  ```
  错误类型 `*CommandError{Args []string; ExitCode int; Stderr string}`，`Error()` 返回 stderr 原文，不截断。

- [ ] **Step 1: 写失败的测试**

```go
// internal/cfd/tunnel_test.go
package cfd

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"cloudflared-client/internal/runner"
)

type fakeRunner struct {
	gotExe  string
	gotArgs []string
	gotEnv  []string
	res     runner.Result
	err     error
}

func (f *fakeRunner) Run(_ context.Context, exe string, args []string, env []string) (runner.Result, error) {
	f.gotExe, f.gotArgs, f.gotEnv = exe, args, env
	return f.res, f.err
}

func (f *fakeRunner) Inherit(_ context.Context, exe string, args []string, env []string) error {
	f.gotExe, f.gotArgs, f.gotEnv = exe, args, env
	return f.err
}

func TestListTunnelsParsesJSONLines(t *testing.T) {
	out := `{"id":"11111111-1111-1111-1111-111111111111","name":"demo","createdAt":"2026-12-15T00:00:00Z","conns":[]}` + "\n"
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: `C:\cf\cloudflared.exe`, CertPath: `C:\x\cert.pem`, R: fr}

	got, err := c.ListTunnels(context.Background())
	if err != nil {
		t.Fatalf("ListTunnels: %v", err)
	}
	if len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("got %+v", got)
	}
	wantArgs := []string{"tunnel", "--output", "json", "--origincert", `C:\x\cert.pem`, "list"}
	if !reflect.DeepEqual(fr.gotArgs, wantArgs) {
		t.Fatalf("args = %v, want %v", fr.gotArgs, wantArgs)
	}
}

func TestListTunnelsIgnoresNonTunnelJSONLines(t *testing.T) {
	out := `{"level":"info","message":"starting","time":"x"}` + "\n" +
		`{"id":"22222222-2222-2222-2222-222222222222","name":"b","createdAt":"2026-12-15T00:00:00Z","conns":[]}` + "\n"
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.ListTunnels(context.Background())
	if err != nil {
		t.Fatalf("ListTunnels: %v", err)
	}
	if len(got) != 1 || got[0].Name != "b" {
		t.Fatalf("got %+v", got)
	}
}

func TestNonZeroExitReturnsCommandErrorWithFullStderr(t *testing.T) {
	stderr := strings.Repeat("x", 5000)
	fr := &fakeRunner{res: runner.Result{ExitCode: 1, Stderr: stderr}}
	c := Client{Exe: "cf", R: fr}
	_, err := c.ListTunnels(context.Background())
	var ce *CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("want *CommandError, got %v", err)
	}
	if ce.ExitCode != 1 || ce.Stderr != stderr {
		t.Fatal("CommandError must carry exit code and untruncated stderr")
	}
}

func TestCreateTunnelParsesPlainTextOutput(t *testing.T) {
	fr := &fakeRunner{res: runner.Result{Stdout: "\nCreated tunnel demo with id 33333333-3333-3333-3333-333333333333\n"}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.CreateTunnel(context.Background(), "demo")
	if err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	if got.ID != "33333333-3333-3333-3333-333333333333" || got.Name != "demo" {
		t.Fatalf("got %+v", got)
	}
	if fr.gotArgs[len(fr.gotArgs)-2] != "create" || fr.gotArgs[len(fr.gotArgs)-1] != "demo" {
		t.Fatalf("args = %v", fr.gotArgs)
	}
}

func TestDeleteTunnelForceFlag(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.DeleteTunnel(context.Background(), "demo", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"-f", "demo"}
	if !reflect.DeepEqual(fr.gotArgs[len(fr.gotArgs)-2:], want) {
		t.Fatalf("args = %v, want suffix %v", fr.gotArgs, want)
	}
}

func TestRouteDNSOverwriteFlag(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.RouteDNS(context.Background(), "demo", "ssh-demo.example.net", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"tunnel", "route", "dns", "-f", "demo", "ssh-demo.example.net"}
	if !reflect.DeepEqual(fr.gotArgs[len(fr.gotArgs)-6:], want) {
		t.Fatalf("args = %v", fr.gotArgs)
	}
}

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cfd/ -v`
Expected: FAIL，报错 `undefined: Client`

- [ ] **Step 3: 写最小实现**

参数拼接顺序固定为：全局参数（`--output json`、`--origincert`、`--config`）在前，子命令在后。测试依赖此顺序。

```go
// internal/cfd/tunnel.go
package cfd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"cloudflared-client/internal/runner"
)

type Client struct {
	Exe        string
	ConfigPath string
	CertPath   string
	R          runner.Runner
}

type TunnelInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Conns     []any     `json:"conns"`
}

type CommandError struct {
	Args     []string
	ExitCode int
	Stderr   string
}

func (e *CommandError) Error() string {
	return e.Stderr
}

func (c Client) globalArgs() []string {
	args := []string{"tunnel", "--output", "json"}
	if c.CertPath != "" {
		args = append(args, "--origincert", c.CertPath)
	}
	if c.ConfigPath != "" {
		args = append(args, "--config", c.ConfigPath)
	}
	return args
}

func (c Client) exec(ctx context.Context, sub ...string) (runner.Result, error) {
	args := append(c.globalArgs(), sub...)
	res, err := c.R.Run(ctx, c.Exe, args, nil)
	if err != nil {
		return res, err
	}
	if res.ExitCode != 0 {
		return res, &CommandError{Args: args, ExitCode: res.ExitCode, Stderr: res.Stderr}
	}
	return res, nil
}

func (c Client) ListTunnels(ctx context.Context) ([]TunnelInfo, error) {
	res, err := c.exec(ctx, "list")
	if err != nil {
		return nil, err
	}
	var out []TunnelInfo
	sc := bufio.NewScanner(strings.NewReader(res.Stdout))
	for sc.Scan() {
		var t TunnelInfo
		if json.Unmarshal(sc.Bytes(), &t) != nil || t.ID == "" {
			continue
		}
		out = append(out, t)
	}
	return out, sc.Err()
}

var createdRe = regexp.MustCompile(`Created tunnel (\S+) with id ([0-9a-f-]{36})`)

func (c Client) CreateTunnel(ctx context.Context, name string) (TunnelInfo, error) {
	res, err := c.exec(ctx, "create", name)
	if err != nil {
		return TunnelInfo{}, err
	}
	m := createdRe.FindStringSubmatch(res.Stdout)
	if m == nil {
		return TunnelInfo{}, fmt.Errorf("无法从 create 输出中解析隧道 ID：%s", strings.TrimSpace(res.Stdout))
	}
	return TunnelInfo{Name: m[1], ID: m[2]}, nil
}

func (c Client) DeleteTunnel(ctx context.Context, name string, force bool) error {
	sub := []string{"delete"}
	if force {
		sub = append(sub, "-f")
	}
	sub = append(sub, name)
	_, err := c.exec(ctx, sub...)
	return err
}

func (c Client) RouteDNS(ctx context.Context, tunnel, hostname string, overwrite bool) error {
	sub := []string{"route", "dns"}
	if overwrite {
		sub = append(sub, "-f")
	}
	sub = append(sub, tunnel, hostname)
	_, err := c.exec(ctx, sub...)
	return err
}

func (c Client) RunTunnel(ctx context.Context, name string) (runner.Result, error) {
	return c.exec(ctx, "run", name)
}

func (c Client) Version(ctx context.Context) (string, error) {
	res, err := c.R.Run(ctx, c.Exe, []string{"--version"}, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Stdout), nil
}
```

注意：`DeleteTunnel` 的 `-f` 必须位于隧道名之前，`RouteDNS` 的 `-f` 必须位于隧道名之前。测试里的断言依赖此顺序。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/cfd/ -v`
Expected: PASS（6 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/cfd/tunnel.go internal/cfd/tunnel_test.go && git commit -m "feat(cfd): wrap cloudflared tunnel commands"`


---

### Task 5: ingress 规则读写与校验

**Files:**
- Create: `internal/cfd/ingress.go`
- Test: `internal/cfd/ingress_test.go`

**Interfaces:**
- Consumes: `cfd.Client`（Task 4），`runner.Runner`
- Produces:
  ```go
  type Rule struct {
      Hostname string `yaml:"hostname,omitempty"`
      Path     string `yaml:"path,omitempty"`
      Service  string `yaml:"service"`
  }
  type Config struct {
      Tunnel          string `yaml:"tunnel"`
      CredentialsFile string `yaml:"credentials-file"`
      Ingress         []Rule `yaml:"ingress"`
  }
  func LoadConfig(path string) (Config, error)
  func SaveConfig(path string, c Config) error
  func (c Client) ValidateIngress(ctx context.Context, configPath string) error
  ```
  `SaveConfig` 先写临时文件，再 `os.Rename` 覆盖，避免写一半损坏。

- [ ] **Step 1: 写失败的测试**

```go
// internal/cfd/ingress_test.go
package cfd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSaveConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	in := Config{
		Tunnel:          "demo",
		CredentialsFile: `C:\x\abc.json`,
		Ingress: []Rule{
			{Hostname: "ssh-demo.example.net", Service: "ssh://localhost:22"},
			{Service: "http_status:404"},
		},
	}
	if err := SaveConfig(path, in); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	out, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if out.Tunnel != "demo" || len(out.Ingress) != 2 || out.Ingress[0].Service != "ssh://localhost:22" {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

func TestSaveConfigLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	if err := SaveConfig(path, Config{Tunnel: "x"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestValidateIngressCallsCloudflaredWithConfig(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.ValidateIngress(context.Background(), `C:\x\config.yml`); err != nil {
		t.Fatal(err)
	}
	want := []string{"tunnel", "--config", `C:\x\config.yml`, "ingress", "validate"}
	if len(fr.gotArgs) != len(want) {
		t.Fatalf("args = %v, want %v", fr.gotArgs, want)
	}
	for i := range want {
		if fr.gotArgs[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, fr.gotArgs[i], want[i])
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/cfd/ -run Ingress -v`
Expected: FAIL，报错 `undefined: Config`

- [ ] **Step 3: 写最小实现**

```go
// internal/cfd/ingress.go
package cfd

import (
	"context"
	"os"

	"gopkg.in/yaml.v3"
)

type Rule struct {
	Hostname string `yaml:"hostname,omitempty"`
	Path     string `yaml:"path,omitempty"`
	Service  string `yaml:"service"`
}

type Config struct {
	Tunnel          string `yaml:"tunnel"`
	CredentialsFile string `yaml:"credentials-file"`
	Ingress         []Rule `yaml:"ingress"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	err = yaml.Unmarshal(b, &c)
	return c, err
}

func SaveConfig(path string, c Config) error {
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c Client) ValidateIngress(ctx context.Context, configPath string) error {
	args := []string{"tunnel", "--config", configPath, "ingress", "validate"}
	res, err := c.R.Run(ctx, c.Exe, args, nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return &CommandError{Args: args, ExitCode: res.ExitCode, Stderr: res.Stderr}
	}
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/cfd/ -run Ingress -v`
Expected: PASS（3 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/cfd/ingress.go internal/cfd/ingress_test.go && git commit -m "feat(cfd): ingress config read/write and validate"`

---

### Task 6: 本地数据目录与 Service Token 存储

**Files:**
- Create: `internal/store/store.go`
- Test: `internal/store/store_test.go`

**Interfaces:**
- Consumes: `secret.Protect` / `secret.Unprotect`（Task 3）
- Produces:
  ```go
  type Store struct{ Dir string }
  func Default() (Store, error)               // %APPDATA%\cloudflared-client（os.UserConfigDir）
  func (s Store) SaveServiceToken(id, secret string) error
  func (s Store) LoadServiceToken() (id, secret string, err error)
  func (s Store) DeleteServiceToken() error
  ```
  落盘文件：`<Dir>\service-token.json`，内容为 `{"id":"<明文ID>","secret":"<DPAPI 密文 base64>"}`。Client ID 不属于机密，可明文保存；Secret 必须是 DPAPI 密文。

- [ ] **Step 1: 写失败的测试**

```go
// internal/store/store_test.go
//go:build windows

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceTokenRoundTripAndNoPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	const id = "abc123.access"
	const secret = "SUPER-SECRET-VALUE-9f8e7d"

	if err := s.SaveServiceToken(id, secret); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "service-token.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatal("secret plaintext must not appear on disk")
	}

	gotID, gotSecret, err := s.LoadServiceToken()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if gotID != id || gotSecret != secret {
		t.Fatalf("got (%q,%q)", gotID, gotSecret)
	}
}

func TestDeleteServiceTokenRemovesFile(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	_ = s.SaveServiceToken("id", "secret")
	if err := s.DeleteServiceToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "service-token.json")); !os.IsNotExist(err) {
		t.Fatal("token file should be removed")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/store/ -v`
Expected: FAIL，报错 `undefined: Store`

- [ ] **Step 3: 写最小实现**

```go
// internal/store/store.go
//go:build windows

package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"cloudflared-client/internal/secret"
)

type Store struct {
	Dir string
}

type tokenFile struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func Default() (Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return Store{Dir: filepath.Join(base, "cloudflared-client")}, nil
}

func (s Store) path() string {
	return filepath.Join(s.Dir, "service-token.json")
}

func (s Store) SaveServiceToken(id, sec string) error {
	enc, err := secret.Protect([]byte(sec))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(tokenFile{ID: id, Secret: base64.StdEncoding.EncodeToString(enc)})
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

func (s Store) LoadServiceToken() (string, string, error) {
	b, err := os.ReadFile(s.path())
	if err != nil {
		return "", "", err
	}
	var f tokenFile
	if err := json.Unmarshal(b, &f); err != nil {
		return "", "", err
	}
	enc, err := base64.StdEncoding.DecodeString(f.Secret)
	if err != nil {
		return "", "", err
	}
	plain, err := secret.Unprotect(enc)
	if err != nil {
		return "", "", errors.New("Service Token 解密失败，请重新录入")
	}
	return f.ID, string(plain), nil
}

func (s Store) DeleteServiceToken() error {
	err := os.Remove(s.path())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/store/ -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/store && git commit -m "feat(store): persist service token with DPAPI"`

---

### Task 7: ssh config 片段与包装脚本生成

**Files:**
- Create: `internal/sshcfg/sshcfg.go`
- Test: `internal/sshcfg/sshcfg_test.go`

**Interfaces:**
- Consumes: 无（纯文本生成，路径由调用方传入）
- Produces:
  ```go
  type Host struct {
      Alias    string // ssh 别名，如 demo-cf
      Hostname string // Access 域名，如 ssh-demo.example.net
      User     string // 如 Administrator
      Script   string // 包装脚本绝对路径
  }
  func SSHConfigBlock(h Host) string
  func WrapperScript(clientExe string) string
  ```
  `WrapperScript` 生成的脚本不含任何 Secret 或 Token ID。脚本只调用客户端自身的 `access-proxy` 子命令（Task 8 实现），由它完成 DPAPI 解密并把凭据设置到子进程环境。这样脚本文件本身可以安全地放在磁盘上。

- [ ] **Step 1: 写失败的测试**

```go
// internal/sshcfg/sshcfg_test.go
package sshcfg

import (
	"strings"
	"testing"
)

const fakeSecret = "SUPER-SECRET-VALUE-9f8e7d"

func TestSSHConfigBlockContainsProxyCommandAndNoSecret(t *testing.T) {
	out := SSHConfigBlock(Host{
		Alias:    "demo-cf",
		Hostname: "ssh-demo.example.net",
		User:     "Administrator",
		Script:   `C:\Users\user\AppData\Local\cloudflared-client\bin\cloudflared-access.ps1`,
	})
	for _, want := range []string{"Host demo-cf", "HostName ssh-demo.example.net", "User Administrator", "ProxyCommand"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, fakeSecret) {
		t.Fatal("ssh config must never contain secret")
	}
	if strings.Contains(out, "%LOCALAPPDATA%") {
		t.Fatal("ssh config must use absolute path, not env var")
	}
}

func TestWrapperScriptDelegatesToClientAndHoldsNoSecret(t *testing.T) {
	out := WrapperScript(`C:\Users\user\AppData\Local\cloudflared-client\cloudflared-client.exe`)
	if strings.Contains(out, fakeSecret) {
		t.Fatal("wrapper must not embed secret")
	}
	if strings.Contains(out, "TUNNEL_SERVICE_TOKEN") {
		t.Fatal("wrapper must not reference token env vars; client sets them")
	}
	if !strings.Contains(out, "access-proxy") {
		t.Fatal("wrapper must delegate to client access-proxy subcommand")
	}
	if strings.Contains(out, "| ") {
		t.Fatal("wrapper must not pipe stdio through PowerShell")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/sshcfg/ -v`
Expected: FAIL，报错 `undefined: Host`

- [ ] **Step 3: 写最小实现**

```go
// internal/sshcfg/sshcfg.go
package sshcfg

import (
	"fmt"
	"strings"
)

type Host struct {
	Alias    string
	Hostname string
	User     string
	Script   string
}

func SSHConfigBlock(h Host) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n", h.Alias)
	fmt.Fprintf(&b, "  HostName %s\n", h.Hostname)
	fmt.Fprintf(&b, "  User %s\n", h.User)
	fmt.Fprintf(&b, "  ProxyCommand pwsh -NoProfile -NonInteractive -File \"%s\" %%h %%p\n", h.Script)
	return b.String()
}

func WrapperScript(clientExe string) string {
	return fmt.Sprintf(`param([string]$TunnelHost, [int]$Port)
$ErrorActionPreference = 'Stop'
& '%s' access-proxy --host $TunnelHost --port $Port
exit $LASTEXITCODE
`, clientExe)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/sshcfg/ -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/sshcfg && git commit -m "feat(sshcfg): generate ssh block and wrapper script"`

---

### Task 8: access-proxy 子命令（DPAPI 解密并注入子进程）

**Files:**
- Create: `internal/proxy/access.go`
- Test: `internal/proxy/access_test.go`
- Modify: `main.go`（识别 `access-proxy` 参数并走 CLI 分支，不启动界面）

**Interfaces:**
- Consumes: `store.Store.LoadServiceToken`（Task 6），`runner.Runner`，`cfd.Client`
- Produces:
  ```go
  func BuildAccessArgs(hostname string) []string   // ["access","ssh","--hostname",<host>]
  func BuildAccessEnv(id, secret string) []string  // ["TUNNEL_SERVICE_TOKEN_ID=...","TUNNEL_SERVICE_TOKEN_SECRET=..."]
  func Run(ctx context.Context, r runner.Runner, exe, hostname string, st store.Store) error
  ```
  `Run` 的 `r` 必须以"继承标准输入输出"方式启动子进程。第一期 `runner.Local` 当前是捕获输出的，因此 `access-proxy` 需要单独的 `runner.Inherit`（见下方实现）。

- [ ] **Step 1: 写失败的测试**

```go
// internal/proxy/access_test.go
package proxy

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildAccessArgs(t *testing.T) {
	got := BuildAccessArgs("ssh-demo.example.net")
	want := []string{"access", "ssh", "--hostname", "ssh-demo.example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildAccessEnvCarriesSecretOnlyInEnvEntries(t *testing.T) {
	env := BuildAccessEnv("cid.access", "SECRET-XYZ")
	want := []string{"TUNNEL_SERVICE_TOKEN_ID=cid.access", "TUNNEL_SERVICE_TOKEN_SECRET=SECRET-XYZ"}
	if !reflect.DeepEqual(env, want) {
		t.Fatalf("got %v", env)
	}
	for _, e := range env {
		if strings.Contains(e, " ") && !strings.Contains(e, "=") {
			t.Fatal("env entry malformed")
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/proxy/ -v`
Expected: FAIL，报错 `undefined: BuildAccessArgs`

- [ ] **Step 3: 写最小实现**

```go
// internal/proxy/access.go
package proxy

import (
	"context"
	"fmt"

	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

func BuildAccessArgs(hostname string) []string {
	return []string{"access", "ssh", "--hostname", hostname}
}

func BuildAccessEnv(id, secret string) []string {
	return []string{
		"TUNNEL_SERVICE_TOKEN_ID=" + id,
		"TUNNEL_SERVICE_TOKEN_SECRET=" + secret,
	}
}

func Run(ctx context.Context, r runner.Runner, exe, hostname string, st store.Store) error {
	id, secret, err := st.LoadServiceToken()
	if err != nil {
		return fmt.Errorf("读取 Service Token 失败：%w", err)
	}
	return r.Inherit(ctx, exe, BuildAccessArgs(hostname), BuildAccessEnv(id, secret))
}
```

`Runner` 接口需要补充 `Inherit` 方法（继承标准输入输出、不捕获），这是对 Task 2 的增补：

```go
// 追加到 internal/runner/runner.go
func (Local) Inherit(ctx context.Context, exe string, args []string, env []string) error {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
```

并把 `Runner` 接口改为：

```go
type Runner interface {
	Run(ctx context.Context, exe string, args []string, env []string) (Result, error)
	Inherit(ctx context.Context, exe string, args []string, env []string) error
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/proxy/ -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

Run: `git add internal/proxy internal/runner && git commit -m "feat(proxy): access-proxy injects service token into child only"`

---

### Task 9: 凭据服务（Service Token 录入与 SSH 配置预览）

**Files:**
- Create: `services/credential_service.go`
- Test: `services/credential_service_test.go`

**Interfaces:**
- Consumes: `store.Store`（Task 6）、`sshcfg`（Task 7）
- Produces:
  ```go
  type CredentialService struct {
      Store      store.Store
      ClientExe  string   // 本客户端 exe 的绝对路径，用于生成包装脚本
      ScriptDir  string   // 包装脚本目录，通常为 %APPDATA%\cloudflared-client\bin
  }
  func (s *CredentialService) SaveServiceToken(id, secret string) error
  func (s *CredentialService) HasServiceToken() (bool, error)
  func (s *CredentialService) MaskedID() (string, error)   // 仅返回前 4 位 + "…"
  func (s *CredentialService) SSHConfigPreview(alias, hostname, user string) (string, error)
  func (s *CredentialService) WriteWrapper() (string, error) // 写入包装脚本，返回绝对路径
  ```

- [ ] **Step 1: 写失败的测试**

```go
// services/credential_service_test.go
//go:build windows

package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudflared-client/internal/store"
)

const testSecret = "SUPER-SECRET-VALUE-9f8e7d"

func newTestCredentialService(t *testing.T) *CredentialService {
	t.Helper()
	dir := t.TempDir()
	return &CredentialService{
		Store:     store.Store{Dir: filepath.Join(dir, "data")},
		ClientExe: `C:\app\cloudflared-client.exe`,
		ScriptDir: filepath.Join(dir, "bin"),
	}
}

func TestHasServiceTokenFalseOnFreshStore(t *testing.T) {
	s := newTestCredentialService(t)
	ok, err := s.HasServiceToken()
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("fresh store must report no token")
	}
}

func TestMaskedIDShowsOnlyPrefix(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid12345.access", testSecret); err != nil {
		t.Fatal(err)
	}
	got, err := s.MaskedID()
	if err != nil {
		t.Fatal(err)
	}
	if got != "cid1…" {
		t.Fatalf("MaskedID = %q, want %q", got, "cid1…")
	}
}

func TestSSHConfigPreviewContainsNoSecret(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid.access", testSecret); err != nil {
		t.Fatal(err)
	}
	preview, err := s.SSHConfigPreview("demo-cf", "ssh-demo.example.net", "Administrator")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, testSecret) {
		t.Fatal("preview must not expose secret")
	}
}

func TestWriteWrapperCreatesScriptWithoutSecret(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid.access", testSecret); err != nil {
		t.Fatal(err)
	}
	path, err := s.WriteWrapper()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("path must be absolute: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), testSecret) {
		t.Fatal("wrapper script must not contain secret")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./services/ -v`
Expected: FAIL，报错 `undefined: CredentialService`

- [ ] **Step 3: 写最小实现**

```go
// services/credential_service.go
//go:build windows

package services

import (
	"errors"
	"os"
	"path/filepath"

	"cloudflared-client/internal/sshcfg"
	"cloudflared-client/internal/store"
)

type CredentialService struct {
	Store     store.Store
	ClientExe string
	ScriptDir string
}

func (s *CredentialService) SaveServiceToken(id, secret string) error {
	if id == "" || secret == "" {
		return errors.New("Client ID 与 Secret 都不能为空")
	}
	return s.Store.SaveServiceToken(id, secret)
}

func (s *CredentialService) HasServiceToken() (bool, error) {
	_, err := os.Stat(filepath.Join(s.Store.Dir, "service-token.json"))
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (s *CredentialService) MaskedID() (string, error) {
	id, _, err := s.Store.LoadServiceToken()
	if err != nil {
		return "", err
	}
	if len(id) <= 4 {
		return "****", nil
	}
	return id[:4] + "…", nil
}

func (s *CredentialService) SSHConfigPreview(alias, hostname, user string) (string, error) {
	script := filepath.Join(s.ScriptDir, "cloudflared-access.ps1")
	return sshcfg.SSHConfigBlock(sshcfg.Host{
		Alias:    alias,
		Hostname: hostname,
		User:     user,
		Script:   script,
	}), nil
}

func (s *CredentialService) WriteWrapper() (string, error) {
	if err := os.MkdirAll(s.ScriptDir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.ScriptDir, "cloudflared-access.ps1")
	if err := os.WriteFile(path, []byte(sshcfg.WrapperScript(s.ClientExe)), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./services/ -v`
Expected: PASS（4 个测试）

- [ ] **Step 5: 提交**

Run: `git add services/credential_service.go services/credential_service_test.go && git commit -m "feat(services): credential service with masked preview"`

---

### Task 10: 第一期手动验收

**Files:** 无代码改动，只做验收并记录结果。

- [ ] **Step 1: 验证 cloudflared 版本**

Run: `cloudflared.exe --version`
Expected: 输出包含 `2026.12.0`

- [ ] **Step 2: 验证本机隧道生命周期（在界面或命令行二选一）**

按顺序执行，每步记录结果：

1. 登录授权：`cloudflared tunnel login`，浏览器授权后 `%USERPROFILE%\.cloudflared\cert.pem` 生成
2. 创建测试隧道：`cloudflared tunnel create demo-test`，`%USERPROFILE%\.cloudflared\` 下出现 `<UUID>.json`
3. 列表确认：`cloudflared tunnel --output json list` 输出中包含 `demo-test`
4. 删除测试隧道：`cloudflared tunnel delete -f demo-test`，再次 list 不再出现

- [ ] **Step 3: 验证 ingress 校验**

写入临时 `config.yml`（含 `ssh://localhost:22` 与 `http_status:404` 兜底），运行 `cloudflared tunnel --config <path> ingress validate`，期望退出码 0。

- [ ] **Step 4: 验证凭据不落明文**

录入 Service Token 后，搜索 `service-token.json`，确认文件中无 Secret 明文。

第一期验收通过后，再编写第二期计划。

