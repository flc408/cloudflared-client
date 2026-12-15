# 贡献指南

感谢参与改进 Cloudflared 客户端。

## 开发前

1. 使用 Windows 10/11 x64、Go 1.26+、Node.js 24+
2. 安装依赖：`npm ci --prefix frontend`
3. 修改 Go 服务方法后重新生成绑定：`wails3 generate bindings -clean=true -time-type=Date`

## 提交前检查

```bash
go test -count=1 ./internal/... ./services/
go vet ./internal/... ./services/
npm run build --prefix frontend
python frontend/tests/ui_regression.py
```

## 隐私与安全要求

- 不要在源码、测试、文档、截图或 Issue 中使用真实域名、账号 ID、隧道 ID、证书、Token 或本机用户路径
- 测试数据请使用 `example.com` / `example.net`、`demo`、`127.0.0.1` 等通用占位值
- 不要提交 `accounts.json`、`settings.json`、`cert.pem`、`clouddns.json`、隧道凭据 JSON、数据库文件或构建产物
- 不允许提交会自动访问真实 Cloudflare/ClouDNS 账号的测试

## Pull Request

- 保持改动聚焦，说明变更目的和验证方式
- UI 或交互改动请附上脱敏截图或测试结果
- 确认未包含任何敏感信息后再提交 PR
