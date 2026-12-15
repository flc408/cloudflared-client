# Cloudflared 客户端

<p align="center">
  <img src="build/appicon.png" width="112" alt="Cloudflared 客户端图标" />
</p>

<p align="center">
  Windows 桌面客户端，统一管理 Cloudflare Tunnel、临时隧道、FRP 隧道、ClouDNS 记录与 SSH/Access 凭据。
</p>

<p align="center">
  <a href="release/CloudflaredClient-Setup-1.0.1.exe">下载 Windows 一键安装包</a> ·
  <a href="#功能特性">功能特性</a> ·
  <a href="#开发与测试">开发与测试</a> ·
  <a href="#安全与隐私">安全与隐私</a>
</p>

## 只需要一个域名，就能把本机服务带到公网；没有域名，也能一键开临时隧道

**Cloudflared 客户端让免费内网穿透变得前所未有的简单。**

只要有一个自有域名并托管到 Cloudflare，不需要公网 IP、不需要购买云服务器、不需要开放路由器端口，也不需要记住复杂的 cloudflared 命令和 YAML 配置，就能把本机的网站、API、NAS、远程桌面、SSH、开发服务等安全地暴露到公网。

- **一个域名即可开始**：在客户端中完成 Cloudflare 浏览器授权后，直接选择已有域名后缀、填写前缀和本地端口，就能自动完成 DNS 路由与隧道配置。
- **没有域名？也能直接用**：内置 Cloudflare Quick Tunnel（临时隧道），无需登录 Cloudflare 账号、无需准备域名，选择本机协议、地址和端口即可一键获得 `https://随机名称.trycloudflare.com` 临时公网地址，支持复制、浏览器打开、实时日志和随时停止。
- **不设固定月流量或带宽上限**：Cloudflare Tunnel 免费方案没有固定套餐流量/带宽配额，日常个人项目、远程访问、文件传输、开发联调都可以长期免费使用（实际速度受本机网络、线路与 Cloudflare 合理使用政策影响）。
- **真正的零命令行体验**：Windows 一键安装包内置 `cloudflared.exe`，下载安装即可使用；支持多账号切换、隧道启停、实时日志、常用端口快捷选择和本地服务地址拆分。
- **安全又省心**：证书、隧道凭据和配置按账号隔离保存在本机，ClouDNS 密码与 Service Token 使用 Windows DPAPI 加密；卸载时可选择彻底清除本地数据。
- **不依赖单一方案**：除 Cloudflare Tunnel 外，还集成 FRP 隧道与 ClouDNS 管理，按需组合主备通道，不受单一服务限制。
- **完全开源、本地可控**：源码、安装包和使用文档全部公开，不收集账号数据，不需要注册额外平台，也不会把你的证书或配置上传到第三方。

> 无论你是想远程访问家里的 NAS、给本地项目临时演示、管理多台机器，还是需要一个稳定的 SSH/远程桌面入口，这个客户端都试图把门槛降到最低：**有域名、点几下，就能用。**

## 界面预览

![主界面预览](docs/screenshots/dashboard.png)

![临时隧道预览](docs/screenshots/quick-tunnel.png)

## 功能特性

- **Cloudflare 多账号管理**：浏览器登录授权、导入证书、账号切换、证书/配置按账号隔离
- **隧道管理**：创建、删除、启停、运行日志、域名与路径绑定、Cloudflare DNS 自动路由
- **临时隧道（Quick Tunnel）**：无需域名和账号，一键生成 `trycloudflare.com` 临时公网地址，带实时日志、复制/打开地址与停止控制
- **域名绑定辅助**：自动读取账号已有域名后缀，只需填写前缀；本地服务拆分为协议/地址/端口并提供常用端口
- **FRP 隧道**：服务器与映射管理、frpc 启停、日志、配置预览
- **ClouDNS**：自动读取账号域名列表、CNAME 记录增删
- **凭据与 SSH**：Service Token 使用 Windows DPAPI 加密保存，生成 SSH 配置预览与包装脚本
- **系统集成**：关闭到托盘、开机自启、登录浏览器选择
- **安装包**：当前用户一键安装，内置 `cloudflared.exe`、WebView2 引导和卸载程序

## 一键安装（Windows）

### 下载与校验

安装包：[CloudflaredClient-Setup-1.0.1.exe](release/CloudflaredClient-Setup-1.0.1.exe)  
校验文件：[release/SHA256SUMS.txt](release/SHA256SUMS.txt)

```powershell
Get-FileHash .\CloudflaredClient-Setup-1.0.1.exe -Algorithm SHA256
```

### 安装步骤

1. 双击 `CloudflaredClient-Setup-1.0.1.exe` 启动安装向导。
2. 若 Windows SmartScreen 提示“未知发布者”，点击 **更多信息 → 仍要运行**（安装包未做代码签名）。
3. 选择安装目录，默认安装到 `%LOCALAPPDATA%\Programs\CloudflaredClient`，无需管理员权限。
4. 点击 **安装**，完成后会自动创建桌面和开始菜单快捷方式，可直接启动客户端。
5. 客户端会自动使用安装目录内置的 `cloudflared.exe`，无需手动配置路径。
6. 首次使用在客户端内点击 **浏览器登录授权** 或 **导入证书文件** 完成 Cloudflare 连接。

### 安装后快速上手

- **临时隧道**：进入“临时隧道”页面，填本机端口，点击“启动临时隧道”，几秒内获得临时公网地址
- **隧道**：新建隧道 → 点击卡片上的“绑定域名” → 填前缀、选后缀、填本地端口 → 保存并绑定
- **FRP 隧道**：填写或选择本机 `frpc.exe` 路径 → 添加服务器和映射 → 启停
- **DNS 记录**：添加 ClouDNS 账号后自动读取域名区域，可管理 CNAME
- **卸载**：开始菜单或 Windows“已安装的应用”中卸载，可选择是否删除本机账号与配置数据

完整操作步骤、数据位置和常见问题见 [docs/INSTALL.md](docs/INSTALL.md)。

> 环境要求：Windows 10/11 x64。FRP 功能需要自行准备 `frpc.exe`；WebView2 Runtime 会在安装时检测并尝试自动安装。

## 项目结构

```text
.
├── main.go                    Wails 入口、系统托盘与桌面事件
├── services/                  业务服务层
├── internal/                  核心模块（账号、cfd、cloudns、frpstore、proxy 等）
├── frontend/                  前端源码、样式与隔离 UI 测试
│   ├── src/main.js
│   ├── public/
│   ├── bindings/              Wails 生成的前端调用绑定
│   └── tests/
├── build/                     图标、平台构建资源、NSIS 安装脚本
├── docs/                      设计文档与界面预览
├── release/                   发布安装包与校验文件
└── .github/                   CI、Issue 模板与 PR 模板
```

## 开发与测试

### 环境要求

- Windows 10/11 x64
- Go 1.26+
- Node.js 24+
- Wails v3 CLI（修改 Go 服务接口并重新生成绑定时需要）

### 运行测试

```bash
go test -count=1 ./internal/... ./services/
go vet ./internal/... ./services/

# 前端隔离回归测试（需要 Python、Playwright 与 Microsoft Edge）
python frontend/tests/ui_regression.py
```

### 本地开发

```bash
# 安装前端依赖
npm ci --prefix frontend

# 如果修改了 Go 服务方法，重新生成 Wails 绑定
wails3 generate bindings -clean=true -time-type=Date

# 启动开发模式
wails3 dev -config ./build/config.yml
```

## 构建

### 构建前端与主程序

```bash
npm ci --prefix frontend
npm run build --prefix frontend

cd build
wails3 generate syso -arch amd64 -icon windows/icon.ico \
  -manifest windows/wails.exe.manifest -info windows/info.json \
  -out ../wails_windows_amd64.syso
cd ..

go build -tags production -trimpath -buildvcs=false \
  -ldflags="-w -s -H windowsgui" -o bin/cloudflared-client.exe
rm -f wails_windows_amd64.syso
```

### 构建一键安装包

1. 准备安装暂存目录 `dist/win-installer/stage/`，放入：
   - `cloudflared-client.exe`
   - `cloudflared.exe`（官方 Windows AMD64 版本）
   - `MicrosoftEdgeWebview2Setup.exe`
   - `README.txt`
2. 使用 NSIS 编译 `build/windows/nsis/cloudflared-client.nsi`

安装包默认安装到 `%LOCALAPPDATA%\Programs\CloudflaredClient`，并注册当前用户卸载项。

## 安全与隐私

- 账号证书、隧道凭据、ClouDNS 密码、设置等运行数据保存在 `%LOCALAPPDATA%\cloudflared-client`
- ClouDNS 密码与 Service Token 使用 Windows DPAPI 加密，仅当前 Windows 用户可解密
- 源码、仓库和安装包中不包含任何真实账号、证书、配置、DNS 记录或本机路径
- 提交 Issue、日志或截图前，请移除真实域名、账号 ID、证书和 Token
- 漏洞报告方式见 [SECURITY.md](SECURITY.md)

## 贡献

欢迎提交 Issue 和 Pull Request。参与开发前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 发布版本

- 当前版本：`v1.0.1`
- 安装包：[release/CloudflaredClient-Setup-1.0.1.exe](release/CloudflaredClient-Setup-1.0.1.exe)
- 源码压缩包：[release/cloudflared-client-v1.0.1-source.zip](release/cloudflared-client-v1.0.1-source.zip)
- 校验文件：[release/SHA256SUMS.txt](release/SHA256SUMS.txt)
- GitHub Releases：https://github.com/flc408/cloudflared-client/releases/tag/v1.0.1
- 变更记录：[CHANGELOG.md](CHANGELOG.md)

## 仓库地址

- GitHub：https://github.com/flc408/cloudflared-client
- 克隆仓库：

```bash
git clone https://github.com/flc408/cloudflared-client.git
cd cloudflared-client
```

## 致谢与第三方组件

- [Cloudflare cloudflared](https://github.com/cloudflare/cloudflared)（Apache-2.0，安装包内置 Windows 版本）
- [Wails v3](https://github.com/wailsapp/wails)（MIT）
- 详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

## 许可证

本项目源码采用 [MIT License](LICENSE)。
