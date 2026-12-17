# Cloudflared 客户端 v1.0.2

- `CloudflaredClient-Setup-1.0.2.exe`：Windows 10/11 x64 一键安装包
- `cloudflared-client-v1.0.2-source.zip`：完整源码压缩包（不含账号、证书、配置与本机数据）
- `SHA256SUMS.txt`：两个发布文件的 SHA-256 校验值

本版本修复浏览器登录授权重复打开标签页/浏览器的问题，并统一通过客户端协议入口单次打开所选浏览器。

安装包内置主程序、`cloudflared.exe` 与 Microsoft Edge WebView2 引导程序，不包含任何账号、证书、配置或本机数据。

> 安装包未进行代码签名，首次运行可能触发 Windows SmartScreen 提示。
