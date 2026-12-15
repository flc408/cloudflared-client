# cloudflared 桌面客户端设计

日期：2026-12-15
状态：待审阅

## 1. 目标

为 cloudflared 提供一个 Windows 桌面客户端，统一管理两台机器上的隧道与服务：

- 本机（LOCAL）
- HOST01（远程，通过 SSH 管理）

功能范围：

1. 隧道管理：登录授权、创建、删除、绑定 DNS、启动、停止、实时日志
2. Windows 服务：安装、启动、停止、开机自启、卸载
3. ingress 规则可视化：图形化编辑 `config.yml` 中的端口与域名映射
4. SSH 客户端配置生成：输出 `~/.ssh/config` 片段，终端可直接 `ssh <别名>` 连接

非目标：

- 不实现 Cloudflare 隧道协议，不替代 cloudflared 本体
- 不管理 Cloudflare 账户级资源（Access 应用、Service Token、域名 NS）。这些由你在控制台手动配置
- 不做 UI 自动化测试

## 2. 架构

```
┌──────────────────────────────┐
│ Wails 桌面界面（WebView2）      │
└──────────────┬───────────────┘
               │ Go 后端
  ┌────────────┼──────────────────────┐
  │            │                      │
  ▼            ▼                      ▼
本地执行器   远程执行器（ssh.exe）   凭据存储（DPAPI）
  │            │
  ▼            ▼
cloudflared.exe   HOST01 上的 cloudflared.exe
config.yml        HOST01 上的 config.yml
```

- 客户端不实现隧道协议。所有隧道操作都通过调用 `cloudflared.exe` 完成。
- 升级 cloudflared 时只替换 exe，客户端行为不变。
- 远程操作通过系统 `ssh.exe` 加用户已有密钥完成。客户端不读取私钥内容。
- 执行器统一接口：`Run(target, args) -> (stdout, stderr, exitCode)`，本地与远程实现相同，便于上层复用。

### 2.1 目标机器

| 机器 | 执行方式 | 通道 |
|---|---|---|
| LOCAL | 直接调用本机 cloudflared.exe | 无 |
| HOST01 | ssh.exe 调用 HOST01 上的 cloudflared.exe | 主：frp；备：Cloudflare Access |

HOST01 的 cloudflared 路径可配置，默认 `C:\Program Files\cloudflared\cloudflared.exe`。

2026-12-15 只读检查结果：HOST01 上 sshd 运行中，cloudflared 尚未安装（该默认路径不存在，PATH 中也找不到）。因此第二期前需要先把 exe 推送到 HOST01。推送前检查版本，版本不一致时提示，不自动覆盖。

## 3. HOST01 的两条通道

### 3.1 主通道（frp）

```
ssh -p 23261 Administrator@vip.bj.frp.one
```

密钥登录，与 Cloudflare 无关。隧道故障时仍可用于修复。

### 3.2 备用通道（Cloudflare Access）

```
ProxyCommand 包装脚本 → cloudflared access ssh --hostname ssh-demo.example.net
```

- 域名：`example.net`（NS 已指向 Cloudflare，状态需在控制台确认为 Active）
- Access 应用：由你在 Zero Trust 手动创建，绑定上述主机名，策略只允许你的邮箱
- 身份验证：Service Token，凭据见第 5 节

### 3.3 切换逻辑

- 默认优先主通道。主通道在超时时间（默认 5 秒）内未建立 SSH 连接，则切换到备用通道。
- 界面显示当前使用的通道，切换时明确标注"已切换到备用通道"。
- 两条通道都依赖 HOST01 的 sshd。备用通道另外依赖 HOST01 上的隧道在线。
- sshd 故障时两条都不可用，界面报告"sshd 或网络不可达"，不做无限重试。

## 4. Cloudflare 侧配置（手动）

以下由你在控制台完成，客户端不创建：

1. Zero Trust → Access → Applications：新建 Self-hosted 应用，域名 `ssh-demo.example.net`，策略仅允许你的邮箱
2. Zero Trust → Access → Service Auth：创建 Service Token，记下 Client ID 与 Client Secret。Secret 只显示一次
3. 把 Access 策略中允许 Service Token 的规则加上（Service Auth 动作）

隧道与 DNS 由客户端通过 cloudflared 命令完成：

- `cloudflared tunnel login`：生成账户级 `cert.pem`，需要你在浏览器授权一次
- `cloudflared tunnel create <name>`
- `cloudflared tunnel route dns <name> ssh-demo.example.net`
- `cloudflared tunnel run <name>`

注意：`cert.pem` 是账户级凭据，能管理该账户下域名的 DNS。需妥善保管，客户端只读取其路径，不上传。

## 5. 凭据与安全

### 5.1 Service Token（方案 a）

- Client ID 与 Secret 在客户端中一次性录入
- 使用 Windows DPAPI（当前用户作用域）加密后存放于客户端数据目录
- 不写入 ssh config、日志、界面或版本库

### 5.2 终端直连：包装脚本

- 客户端生成包装脚本 `cloudflared-access.ps1`，位于 `%LOCALAPPDATA%\cloudflared-client\bin\`。写入 ssh config 时必须替换为解析后的绝对路径，OpenSSH for Windows 不展开环境变量
- 脚本通过 DPAPI 解密 Secret，把 `TUNNEL_SERVICE_TOKEN_ID` 与 `TUNNEL_SERVICE_TOKEN_SECRET` 设置到即将启动的 cloudflared 子进程环境中，再执行 `cloudflared access ssh`。Secret 只存在于该子进程的内存环境中，不写入文件，不出现在命令行参数里
- 包装脚本必须让 cloudflared 直接继承 ssh 的标准输入输出，不经 PowerShell 管道转发。SSH 字节流是二进制，经 PowerShell 文本管道会损坏。实现时使用 `System.Diagnostics.Process`，设置 `UseShellExecute=false` 且不重定向标准流
- 生成的 ssh config 片段（路径为示例，实际由客户端写入绝对路径）：

```
Host demo-cf
  HostName ssh-demo.example.net
  User Administrator
  ProxyCommand pwsh -NoProfile -NonInteractive -File "C:\Users\user\AppData\Local\cloudflared-client\bin\cloudflared-access.ps1" %h %p
```

- 终端执行 `ssh demo-cf` 即可连接

### 5.3 其他

- 生成的 ssh config 片段不含 Secret
- 日志中对 Secret 做脱敏，只保留前 4 位
- 删除凭据时同时删除加密文件与包装脚本

## 6. 错误处理

| 场景 | 处理 |
|---|---|
| cloudflared 命令失败 | 展示 stderr 原文与退出码，不吞错误 |
| 主通道超时 | 自动切换备用通道，界面标注 |
| 两条通道都不通 | 报告"sshd 或网络不可达"，停止，不无限重试 |
| `cert.pem` 缺失 | 提示执行 `tunnel login`，不自动弹浏览器 |
| 远程与本地 cloudflared 版本不一致 | 提示，不自动覆盖 |
| DPAPI 解密失败（换用户或文件损坏） | 提示重新录入 Service Token |

## 7. 测试

单元测试：

- ingress YAML 读写与校验（对应 `cloudflared tunnel ingress validate`）
- DPAPI 加解密往返
- ssh config 生成，断言输出不含 Secret
- 包装脚本生成，断言不含 Secret 明文

集成测试（手动，在 HOST01 上执行一次）：

- `tunnel create` → `route dns` → `run` → 备用通道 `ssh demo-cf` 连通
- 主通道断开后自动切换到备用通道

界面：用实际运行的客户端手动走一遍主流程。

## 8. 分期

第一期：本机能力

- 隧道管理（登录、创建、删除、DNS、启停、日志）
- ingress 可视化编辑
- ssh config 与包装脚本生成
- 凭据录入与 DPAPI 存储

第二期：HOST01 远程管理

- 通过 frp 主通道执行远程 cloudflared 命令
- 远程隧道管理与 ingress 编辑
- 版本检查与推送

第三期：备用通道与服务

- 备用通道自动切换
- Windows 服务安装、启停、开机自启、卸载（本机与 HOST01）

每期可独立验证。

## 9. 开放问题

- 无。凭据方案 (a) 与分期已确认。

## 10. 实施前提

- Wails 版本：v3.1.0（goproxy 上的最新稳定版，2026-11-01 发布）。v2 仍可用（最新 v2.17.2），但新项目优先 v3
- 本机 Go 为 go1.26.4，GOTOOLCHAIN=auto，客户端 go.mod 以实际需要为准
- cloudflared 本体不在本项目构建范围内，直接使用已下载的 `cloudflared-windows-amd64.exe`（2026.12.0）
- WebView2 158 已安装
- 项目路径：`E:\Agent\cloudflared-client`
