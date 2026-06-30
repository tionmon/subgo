# SubGo

一个只做节点分享的小服务：远程添加、导入和删除节点，并输出 V2Ray 通用 Base64 订阅。它不处理分流、路由规则或订阅转换。

支持的分享 URI scheme：`vmess`、`vless`、`trojan`、`ss`、`ssr`、`socks`、`http`、`https`、`hysteria2`、`tuic`。最终能否使用某种协议由订阅客户端决定。

## 一键部署（推荐）

准备一台 Linux 服务器，运行：

```bash
curl -fsSL https://raw.githubusercontent.com/tionmon/subgo/main/deploy.sh | bash
```

脚本会自动完成以下工作，无需手工修改配置文件：

- 检测并按需安装 Docker 与 Docker Compose；
- 自动生成订阅 Token 和管理 API Key；
- 交互选择端口和节点清理策略；
- 域名留空时用 `IP:端口` 提供 HTTP 服务；填写已解析域名时，自动部署 Caddy 并申请 HTTPS 证书；
- 检测 UFW 或 firewalld 后询问是否自动放行所需端口；
- 启动服务、执行健康检查并打印订阅地址。

再次运行 `bash deploy.sh`，可以更新/重新部署、修改配置、查看订阅信息、跟踪日志或停止服务。现有配置和节点数据会保留。

也可以克隆仓库后运行：

```bash
git clone https://github.com/tionmon/subgo.git
cd subgo
bash deploy.sh
```

### 无交互部署

自动化环境可通过变量覆盖默认值：

```bash
curl -fsSL https://raw.githubusercontent.com/tionmon/subgo/main/deploy.sh | \
  env SUBGO_NONINTERACTIVE=1 SUBGO_PORT=8080 bash
```

绑定域名时使用 `SUBGO_DOMAIN=sub.example.com`。默认清理策略是 `never`，可通过 `SUBGO_CLEANUP_POLICY=daily`、`weekly` 或 `on-import` 修改。

## 本地启动

需要 Go 1.24+：

```powershell
$env:SUBSCRIPTION_TOKEN = "请换成长随机字符串"
$env:API_KEY = "请换成另一个长随机字符串"
$env:CLEANUP_POLICY = "never"
go run ./cmd/subgo
```

服务默认监听 `:8080`，数据保存在 `./data/nodes.json`。

也可以用 Docker Compose：

```powershell
Copy-Item .env.example .env
# 修改 .env 中的两个密钥，然后启动
docker compose up -d --build
```

## 订阅地址

把下面地址填入 v2rayN、v2rayNG 等客户端：

```text
https://你的域名/c/?token=你的订阅TOKEN
```

也支持路径形式：

```text
https://你的域名/sub/你的订阅TOKEN
```

默认响应是“多条分享 URI 以换行拼接后整体 Base64”的 V2Ray 通用订阅。调试时可加 `&format=raw` 查看原始 URI。

## 管理 API

所有 `/api/*` 接口都要携带管理密钥：

```text
Authorization: Bearer 你的API_KEY
```

也可以使用 `X-API-Key` 请求头。完整定义见 [openapi.yaml](./openapi.yaml)。

### 添加一条节点

```bash
curl -X POST "http://localhost:8080/api/nodes" \
  -H "Authorization: Bearer your-api-key" \
  -H "Content-Type: application/json" \
  -d '{"uri":"vless://user@example.com:443?security=tls#demo"}'
```

相同 URI 会自动去重。

### 批量导入

直接发送多行分享 URI：

```bash
curl -X POST "http://localhost:8080/api/import" \
  -H "Authorization: Bearer your-api-key" \
  -H "Content-Type: text/plain" \
  --data-binary @nodes.txt
```

`nodes.txt` 也可以是一个已有的 V2Ray Base64 订阅。JSON 导入示例：

```bash
curl -X POST "http://localhost:8080/api/import" \
  -H "Authorization: Bearer your-api-key" \
  -H "Content-Type: application/json" \
  -d '{"uris":["vmess://...","vless://..."],"replace":true}'
```

`replace: true` 会先清空已有节点再写入本批节点。纯文本导入可用 `POST /api/import?replace=true` 达到同样效果。

### 查询和删除

```bash
# 查询，响应中会返回每条节点的 id
curl "http://localhost:8080/api/nodes" \
  -H "Authorization: Bearer your-api-key"

# 删除一条
curl -X DELETE "http://localhost:8080/api/nodes/节点ID" \
  -H "Authorization: Bearer your-api-key"

# 删除全部
curl -X DELETE "http://localhost:8080/api/nodes" \
  -H "Authorization: Bearer your-api-key"
```

## 自动清理

通过 `CLEANUP_POLICY` 选择策略：

| 值 | 行为 |
|---|---|
| `never` | 不自动删除，默认值 |
| `daily` | 删除创建时间超过 24 小时的节点 |
| `weekly` | 删除创建时间超过 7 天的节点 |
| `on-import` | 每次成功调用批量导入 API 时，用新一批节点替换旧节点 |

`daily` 和 `weekly` 会在启动时检查一次，此后按 `CLEANUP_CHECK_INTERVAL` 检查，默认每小时。单条添加接口不会触发 `on-import` 清理。

## 配置

| 环境变量 | 必填 | 默认值 | 说明 |
|---|---:|---|---|
| `SUBSCRIPTION_TOKEN` | 是 | - | 读取订阅使用的 token |
| `API_KEY` | 是 | - | 管理 API 密钥，必须与订阅 token 不同 |
| `LISTEN_ADDR` | 否 | `:8080` | HTTP 监听地址 |
| `DATA_FILE` | 否 | `./data/nodes.json` | JSON 数据文件 |
| `CLEANUP_POLICY` | 否 | `never` | 清理策略 |
| `CLEANUP_CHECK_INTERVAL` | 否 | `1h` | 定时检查间隔，Go duration 格式 |

公网部署请在服务前放置 Caddy、Nginx 等反向代理并启用 HTTPS。节点 URI 往往包含连接凭据，不要把订阅 token 或 API Key 写入公开仓库、公开日志或聊天记录。

## 测试

```bash
go test ./...
```
