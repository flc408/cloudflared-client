# 安装与使用指南

## 系统要求

- Windows 10 或 Windows 11（64 位）
- Microsoft Edge WebView2 Runtime（安装包会检测并尝试自动安装）
- 使用 FRP 隧道时，需要自行准备 `frpc.exe`
- 使用 Cloudflare Tunnel 自定义域名时，需要有自己的 Cloudflare 账号和域名
- 使用临时隧道（Quick Tunnel）时，无需 Cloudflare 账号和域名

## 下载安装包

从仓库获取 Windows 一键安装包：

- 安装包：`release/CloudflaredClient-Setup-1.0.1.exe`
- 校验文件：`release/SHA256SUMS.txt`
- GitHub 仓库：`https://github.com/flc408/cloudflared-client`

校验安装包（可选，推荐）：

```powershell
Get-FileHash .\CloudflaredClient-Setup-1.0.1.exe -Algorithm SHA256
```

将输出结果与 `SHA256SUMS.txt` 中的值对比。

## 安装步骤

1. 双击 `CloudflaredClient-Setup-1.0.1.exe`。
2. 如果 Windows SmartScreen 提示“未知发布者”，点击 **更多信息 → 仍要运行**。安装包未做代码签名，这是正常提示。
3. 在安装向导中选择安装目录。默认安装到：

   ```text
   %LOCALAPPDATA%\Programs\CloudflaredClient
   ```

   默认安装为当前用户安装，不需要管理员权限。
4. 点击 **安装**，等待文件复制完成。
5. 安装程序会创建桌面快捷方式和开始菜单快捷方式，并可勾选立即启动客户端。
6. 安装包内置 `cloudflared.exe`，客户端启动后会自动使用安装目录中的版本，无需手动配置 Cloudflare 路径。

## 首次使用

### 1. 登录或导入 Cloudflare 账号

打开客户端后进入 **隧道** 页面：

- 点击 **浏览器登录授权**：按提示在浏览器中完成 Cloudflare 登录并选择域名。
- 或点击 **导入证书文件**：选择已有的 `cert.pem`。
- 需要管理多个 Cloudflare 账号时，可以使用 **浏览器添加账号**，账号之间的证书、凭据和配置会相互隔离。
- 可在 **设置** 中选择每次授权使用的浏览器；等待授权时可点击 **取消授权**。

### 2. 无需域名：直接使用临时隧道

如果只是想临时把本机服务分享到公网，可以进入左侧 **临时隧道** 页面：

1. 选择协议（HTTP/HTTPS），填写本机地址和端口（或点击常用端口快捷按钮）。
2. 点击 **启动临时隧道**，客户端会调用 cloudflared Quick Tunnel，无需登录账号或准备域名。
3. 几秒后页面会显示 `https://随机名称.trycloudflare.com` 临时公网地址。
4. 可以点击 **复制** 分享地址，或点击 **打开** 在浏览器中访问。
5. 使用完毕点击 **停止临时隧道**。每次启动都会生成新的随机地址。

> 临时隧道地址无需认证即可公网访问，仅建议用于临时演示、远程调试和个人测试，请勿暴露敏感服务。

### 3. 新建或选择隧道

- 点击右上角 **新建隧道**，输入隧道名称（字母、数字、连字符）。
- 隧道卡片上的开关用于启动/停止隧道，**日志** 可实时查看最近运行输出。

### 4. 绑定域名和本地服务

点击隧道卡片上的 **绑定域名**：

1. 填写域名前缀（例如 `app`）。
2. 从下拉列表选择账号下已有的域名后缀，客户端会自动组成完整域名。
3. 路径可选（例如 `/api`），留空表示匹配整个域名。
4. 选择协议（HTTP/HTTPS/SSH/TCP/RDP），填写本机地址和端口，或点击常用端口快捷按钮。
5. 点击 **保存并绑定**，客户端会创建对应的 Cloudflare DNS 路由并写入隧道配置。

如果隧道正在运行，保存后会自动重启使配置生效。

### 5. 使用 FRP 隧道（可选）

1. 进入 **FRP 隧道** 页面。
2. 配置本机 `frpc.exe` 路径，可以直接点击 **选择** 选择文件。
3. 添加 FRP 服务器（地址、端口、Token）。
4. 添加映射并填写本地端口/远程端口，保存后可单独启停和查看日志。

### 6. 使用 ClouDNS（可选）

1. 进入 **DNS 记录** 页面，添加 ClouDNS 账号（Auth ID、Auth Password）。
2. 选择账号后会自动读取可用的域名区域。
3. 可查看或添加 CNAME 记录。

### 7. 凭据与 SSH（可选）

进入 **凭据与 SSH** 页面：

- Service Token 会使用 Windows DPAPI 加密保存到本机。
- 可填写 SSH 别名、用户和 Access 域名生成 `~/.ssh/config` 片段，并写入访问包装脚本。

## 设置说明

进入 **设置** 页面可以：

- 修改 Cloudflare 登录授权使用的浏览器（默认/Edge/Chrome/Firefox/自定义）
- 开启或关闭“关闭窗口时最小化到任务栏托盘”
- 开启或关闭“开机自动启动”

## 数据位置

客户端运行数据保存在：

```text
%LOCALAPPDATA%\cloudflared-client
```

其中包括多账号证书、隧道凭据、配置、设置和 ClouDNS 账号数据。安装目录本身不保存账号数据和配置。

## 卸载

方式一：Windows **设置 → 应用 → 已安装的应用** 中找到 **Cloudflared 客户端** 卸载。

方式二：开始菜单中的 **Cloudflared 客户端 → 卸载 Cloudflared 客户端**，或运行安装目录下的 `uninstall.exe`。

卸载时会询问是否同时删除本机保存的账号、证书和配置数据：

- 选择 **否**：保留 `%LOCALAPPDATA%\cloudflared-client`，下次安装可继续使用
- 选择 **是**：一并删除本地账号和配置数据

## 常见问题

### 双击后没有反应或 SmartScreen 拦截

安装包未签名，首次运行请点击“更多信息 → 仍要运行”。若客户端启动失败，请确认系统已安装 WebView2 Runtime。

### 登录后浏览器没有打开

确认 **设置** 中的登录浏览器可正常启动；若使用自定义浏览器，请填写正确的 `.exe` 绝对路径。授权等待期间可以在界面取消授权。

### 绑定域名提示 Tunnel not found

确认当前选择的 Cloudflare 账号与隧道所属账号一致。客户端已对每个账号使用隔离的 cloudflared 配置，避免读取本机旧账号配置；如果仍有问题，请切换账号后刷新隧道列表再绑定。

### FRP 无法启动

确认已在 **FRP 隧道** 页面选择正确的 `frpc.exe`，并检查服务器地址、端口和 Token。

### 如何完全清除本机数据

卸载时选择删除数据，或手动删除目录：

```text
%LOCALAPPDATA%\cloudflared-client
```
