# 安全说明

## 报告漏洞

请不要在公开 Issue 中披露安全问题或敏感数据。请通过 GitHub Security Advisories（仓库 `Security` → `Report a vulnerability`）私下报告，并尽量提供：

- 受影响版本与 Windows 版本
- 复现步骤或最小示例
- 影响说明

**不要提交**真实 `cert.pem`、隧道凭据 JSON、API Token、ClouDNS 密码、账号 ID、真实域名或本机路径；如需演示请使用脱敏数据或 `example.com`。

## 数据保护

- 客户端运行数据保存在 `%LOCALAPPDATA%\cloudflared-client`，不会写入程序安装目录
- ClouDNS 密码与 Service Token 通过 Windows DPAPI 加密，仅当前用户可解密
- 多账号的证书、隧道凭据与配置按账号 ID 隔离保存
- 卸载程序仅在用户明确确认后删除本地账号与配置数据
- 仓库和安装包不包含任何真实凭据或本机数据

## 支持的版本

| 版本 | 支持状态 |
| --- | --- |
| 1.0.x | 支持 |
