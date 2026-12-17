# Cloudflared 客户端 v1.0.3

- `CloudflaredClient-Setup-1.0.3.exe`：Windows 10/11 x64 一键安装包
- `cloudflared-client-v1.0.3-source.zip`：完整源码压缩包（不含账号、证书、配置与本机数据）
- `SHA256SUMS.txt`：两个发布文件的 SHA-256 校验值

本版本修复浏览器登录授权未打开所选浏览器的问题：授权 URL 由客户端进程单次启动所选浏览器，协议入口仅负责校验和拦截 cloudflared 的自动打开。

安装包内置主程序、`cloudflared.exe` 与 Microsoft Edge WebView2 引导程序，不包含任何账号、证书、配置或本机数据。

> 安装包未进行代码签名，首次运行可能触发 Windows SmartScreen 提示。
