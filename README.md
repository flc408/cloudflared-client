# Cloudflared 客户端

Windows 桌面客户端，统一管理 Cloudflare Tunnel、FRP 隧道、ClouDNS 记录以及 SSH/Access 凭据。基于 Go + Wails v3 + WebView2，前端使用原生 HTML/CSS/JavaScript。

## 功能

- Cloudflare 多账号管理：浏览器授权、导入证书、账号切换与数据隔离
- 隧道管理：创建、删除、启停、运行日志、域名/路径绑定与 Cloudflare DNS 路由
- 域名绑定辅助：选择已有域名后缀只填前缀，本地服务提供协议/地址/端口拆分和常用端口
- FRP 隧道：服务器与映射管理、frpc 启停、日志与配置预览
- ClouDNS：CNAME 记录增删，自动读取账号域名列表
- 凭据与 SSH：Service Token（Windows DPAPI 加密）、SSH 配置预览与包装脚本
- 系统集成：关闭到托盘、开机自启、登录浏览器选择

## 环境要求

- Windows 10/11 x64
- WebView2 Runtime（安装包会检测并尝试安装）
- 开发环境：Go 1.26+、Node.js、Wails v3 CLI
- `cloudflared.exe`：安装包已内置；源码运行时可放到程序同目录或通过设置指定路径
- `frpc.exe`：FRP 功能使用时自行配置路径

## 源码结构

```
main.go                 Wails 入口、托盘、系统事件
services/               业务服务（隧道、账号、FRP、ClouDNS、设置、凭据）
internal/               核心模块
  accounts/             多账号证书与配置隔离
  autostart/            开机自启注册表封装
  browser/              登录浏览器解析与授权 URL 启动
  cfd/                  cloudflared CLI 与 Cloudflare API
  cloudns/              ClouDNS API 与加密存储
  frpstore/             FRP 配置存储
  proxy/                cloudflared access 代理
  runner/               子进程执行与流式输出
  secret/               Windows DPAPI
  sshcfg/               SSH 配置生成
  store/                设置存储
frontend/               前端源码、样式与隔离 UI 测试
build/                  图标、Windows 资源、NSIS 安装脚本
docs/                   设计与阶段性文档
```

## 开发与测试

```bash
# 生成 Wails 前端绑定并构建前端
wails3 generate bindings -clean=true -time-type=Date
npm --prefix frontend run build

# 运行后端测试
go test -count=1 ./internal/... ./services/
go vet ./internal/... ./services/

# 运行前端隔离回归测试（需要 Python + Playwright + Edge）
python frontend/tests/ui_regression.py
```

## 构建 Windows 程序

```bash
cd build
wails3 generate syso -arch amd64 -icon windows/icon.ico \
  -manifest windows/wails.exe.manifest -info windows/info.json \
  -out ../wails_windows_amd64.syso
cd ..
go build -tags production -trimpath -buildvcs=false \
  -ldflags="-w -s -H windowsgui" -o bin/cloudflared-client.exe
rm -f wails_windows_amd64.syso
```

## 构建一键安装包

1. 将 `cloudflared.exe`、主程序放入 `dist/win-installer/stage/`；
2. 把 WebView2 引导程序 `MicrosoftEdgeWebview2Setup.exe` 和 `README.txt` 放入同一目录；
3. 使用 NSIS 编译 `build/windows/nsis/cloudflared-client.nsi`。

安装包为当前用户安装到 `%LOCALAPPDATA%\Programs\CloudflaredClient`，自动创建桌面/开始菜单快捷方式并提供卸载程序；卸载时可选择是否删除本机账号与配置数据。

## 本地数据位置

运行数据保存在 `%LOCALAPPDATA%\cloudflared-client`，包括：

- `accounts.json` 与 `accounts/<accountId>/`：账号证书、隧道凭据和配置
- `settings.json`：客户端设置
- `clouddns.json`：ClouDNS 账号（密码使用 DPAPI 加密）
- `frp/`：FRP 配置

这些文件不会包含在源码仓库或安装包中。请勿将真实证书、账号数据或配置文件提交到 Git。
