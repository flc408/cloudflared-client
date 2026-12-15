## 变更说明

<!-- 说明本次修改的目的与主要内容 -->

## 验证方式

- [ ] `go test -count=1 ./internal/... ./services/`
- [ ] `go vet ./internal/... ./services/`
- [ ] `npm run build --prefix frontend`
- [ ] `python frontend/tests/ui_regression.py`（如涉及前端）

## 隐私检查

- [ ] 未包含真实账号、域名、隧道 ID、证书、Token 或本机路径
- [ ] 未提交 `accounts.json`、`settings.json`、`cert.pem` 或数据库文件
- [ ] 测试数据均使用 `example.com` / `example.net` / `demo` 等占位值
