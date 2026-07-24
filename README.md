# Smart Alert Aggregator（智能聚合告警）

[中文](#中文) | [English](#english)

仓库：[`lzb12/alarm-noise-reduction`](https://github.com/lzb12/alarm-noise-reduction)

---

## 中文

### 这个组件是做什么的？

**Smart Alert Aggregator** 是面向 Prometheus 的 **告警聚合与通知网关**。

**不再强依赖 Alertmanager**：可直接对接 Prometheus 数据源，在控制台用 PromQL 自建 / 导入告警规则并评估；也可继续接收 Alertmanager Webhook（可选兼容）。

核心目标：

> 把碎片化、易刷屏的告警按规则智能合并，再发到飞书 / 钉钉 / 企业微信，减少告警噪音。

### 解决什么问题？

| 场景 | 常见原始行为 | 本组件处理后 |
|------|-------------|--------------|
| 入口异常，几十个域名同时探测失败 | 每个域名一条消息 | 按 `alertname` 合并成 **1 条** |
| 同一规则在多台机器触发 | 每台机器一条 | 合并为一条，展示全部实例 |
| 同一组 firing 反复触发 | 持续重复推送 | Redis 冷却期内抑制；**仅新目标会再通知** |
| 告警恢复 | 默认不通知或噪音大 | 可发送绿色 **Resolved** 恢复通知 |

### 架构位置

```
Prometheus  ←── PromQL 评估 / 导入规则
    │
Smart Alert Aggregator  ← 规则 + 聚合 + Redis 降噪 + 通知 + Vue 控制台
    │                    Redis（会话 8h + 通知去重）
飞书 / 钉钉 / 企业微信

浏览器 ──同端口──▶ Gin（/api/v1 + Vue SPA）
```

可选：`Prometheus → Alertmanager → Webhook → 本组件 → 飞书/钉钉/企微`

---

### 重构后架构（当前代码）

相对旧版（内嵌 `web/static` + 内存会话/冷却），当前仓库已完成分层重构：

| 层级 | 目录 | 职责 |
|------|------|------|
| 入口 | `cmd/main.go` | 打开 SQLite / Redis，组装 service → controller → router |
| 路由 | `internal/router` | `/api/v1/*` 路由表、SPA 静态托管 |
| 控制层 | `internal/controller` | HTTP Handler |
| 业务层 | `internal/service` | 用户/角色/分组/标签/数据源/规则/屏蔽等业务 |
| 模型层 | `internal/model` | GORM 实体 + `data/app.db` 迁移 |
| 中间件 | `internal/middleware` | CORS、Bearer 鉴权、权限校验 |
| Redis | `internal/redisx` | 登录会话、告警通知冷却去重 |
| 引擎 | `internal/engine` | 聚合窗口、增量通知、恢复 |
| 前端 | `frontend/` | Vue3 + Vite + Element Plus + Pinia（生产构建到 `web/dist`） |

**已移除 / 不再使用：**

- 旧版 `web/static/*.html/js` 控制台（改为 Vue SPA）
- 内存 Bearer Session、内存 `lastByRule` 作为冷却真源（改为 Redis；内存仅测试回退）
- 各业务 JSON store 作为主存储（改为 GORM SQLite；旧 JSON 仅首次空库导入）

**存储分工：**

| 数据 | 存储 |
|------|------|
| 用户 / 角色 / 分组 / 标签 / 数据源 / 告警规则 / 屏蔽 | SQLite `database.path`（默认 `data/app.db`） |
| 登录 Token | Redis `saa:session:{token}`，TTL = `auth.session_ttl`（默认 **8h**） |
| 通知去重（按规则+目标） | Redis `saa:cd:{ruleKey}`，TTL = `notification.cooldown` |
| 通知历史 | 独立 SQLite `history.db_path` |

---

### 核心能力

- **Prometheus 数据源**：添加 / 测试连通
- **告警规则（夜莺风格）**：自建 PromQL 或从 Prometheus 导入并周期评估
- **业务分组**：规则、通道、用户/角色、数据源可按组隔离
- **标签分组 + 分级聚合**：主机 / 黑盒目标入标签，S1/S2/S3，标签内合并通知
- **可选** Alertmanager Webhook：`POST /api/v1/webhook/alertmanager`
- **按 `alertname` 聚合** + 固定窗口（默认 60s）
- **Redis 重复抑制（增量通知）**：冷却期内已发过的目标不再进消息；**只发送新出现的目标**
- **登录会话 Redis**：默认 8 小时过期；改密 / 禁用 / 删除用户会吊销会话
- **Vue3 控制台**：同端口托管；RBAC；品牌名/头像可点侧栏修改
- **时间段屏蔽**、统一模板、飞书/钉钉/企微重试
- **通道测试**：控制台可对单个通道发测试消息

### 重复告警怎么工作？

1. 告警进入聚合窗口 → 聚合 → **真正发送成功后**写入 Redis（TTL = 重复告警时间）
2. 再次评测到同一批目标且仍在 TTL 内 → **不发送**
3. 冷却期内又出现**新目标** → 只把**新目标**聚合成一条发出（不把旧目标再塞进消息）
4. 进程重启 / 多实例：冷却状态在 Redis，不丢；发送前有短锁防双发

---

### 依赖

- Go **1.24+**
- **Redis**（必选，会话 + 去重）
- Node.js 20+（仅构建前端时需要）
- Docker / Compose V2（可选一键部署）

---

### 快速开始

#### 1. 配置

```bash
cp config/config.example.yaml config/config.yaml
```

关键项：

```yaml
server:
  port: 8088
  ui_dir: web/dist

database:
  path: data/app.db

redis:
  enabled: true
  addr: 127.0.0.1:6379
  key_prefix: "saa:"

auth:
  session_ttl: 8h

aggregation:
  wait_time: 60s

notification:
  cluster: default
  cooldown: 2h          # 重复告警时间 = Redis 去重 TTL
  send_resolved: true
  channels:
    feishu:
      enabled: true
      webhook_url: https://open.feishu.cn/open-apis/bot/v2/hook/xxxx
```

#### 2. 本地运行

先启动 Redis，再：

```bash
# 方式 A：同端口（接近生产）
make build-frontend
go run ./cmd -config config/config.yaml
# → http://127.0.0.1:8088/

# 方式 B：前后端分离开发
# 终端 1
go run ./cmd -config config/config.yaml
# 终端 2
cd frontend && npm install && npm run dev
# → http://127.0.0.1:5173/（Vite 代理 /api → :8088）
```

默认账号：`admin` / `admin123`（请尽快改密）。

#### 3. Docker Compose（含 Redis）

```bash
docker rm -f smart-alert-aggregator saa-redis 2>/dev/null || true
docker compose up -d --build
```

打开 <http://localhost:8088/>。Compose 会启动 `redis` + 应用，并把配置里的 Redis 地址指到服务名 `redis:6379`。

#### 4. 二进制构建

```bash
make build          # → dist/smart-alert-aggregator
make build-linux
make build-frontend # frontend/dist → web/dist
```

生产 systemd 单元见 `deploy/smart-alert-aggregator.service`。

#### 5. 控制台推荐接入顺序

1. 登录 → 改密  
2. **业务分组**  
3. **通知方式**（全局或按分组；可点「测试」）  
4. **数据源** → 测试连接  
5. **告警规则** → 新建或从 Prometheus 导入并启用  
6. （可选）用户 / 角色 / 标签分组  

#### 6. 可选：Alertmanager Webhook

```yaml
receivers:
  - name: smart-aggregator
    webhook_configs:
      - url: http://<host>:8088/api/v1/webhook/alertmanager
        send_resolved: true
```

---

### Web 控制台

| 页面 | 权限 | 功能 |
|------|------|------|
| 活跃告警 | `page.alerts` | firing 告警，一键屏蔽 |
| 屏蔽规则 | `page.mutes` | 创建 / 解除时间窗屏蔽 |
| 通知方式 | `page.channels` | 全局/分组通道 + 测试发送 |
| 通知历史 | `page.history` | 已发送内容（可点开详情） |
| 标签分组 | `page.tags` | 主机/域名入组，分级聚合 |
| 数据源 | `page.datasources` | Prometheus 管理 |
| 即时查询 | `page.query` | PromQL Instant/Range |
| 告警规则 | `page.rules` | 自建/导入；批量启停删除 |
| 业务分组 | `page.groups` | 分组与通道归属 |
| 用户 / 角色 | `page.users` / `page.roles` | RBAC |

侧栏品牌（默认「星绘」）可点击修改名称、副标题、头像。

`GET /healthz` 与 `POST /api/v1/webhook/alertmanager` **无需登录**；其余 API 需 `Authorization: Bearer <token>`。

---

### API 摘要

| Method | Path | Auth | 说明 |
|--------|------|------|------|
| GET | `/healthz` | 公开 | 健康检查 |
| POST | `/api/v1/webhook/alertmanager` | 公开 | Alertmanager |
| POST | `/api/v1/auth/login` | 公开 | 登录（会话写 Redis） |
| POST | `/api/v1/auth/logout` | 登录 | 注销 |
| GET | `/api/v1/auth/me` | 登录 | 当前用户与权限 |
| POST | `/api/v1/auth/password` | 登录 | 改密（吊销该用户全部会话） |
| \* | `/api/v1/users` `/roles` `/groups` `/tags` | RBAC | 用户角色分组标签 |
| \* | `/api/v1/datasources` `/alert-rules` `/query` | RBAC | 数据源规则查询 |
| \* | `/api/v1/mutes` `/alerts/*` `/dashboard` | RBAC | 屏蔽与告警 |
| GET/PUT | `/api/v1/settings/notification` | `page.channels` | 全局通知 |
| POST | `/api/v1/settings/notification/test` | `page.channels` | 通道测试 |
| GET/PUT | `/api/v1/brand` | 登录 | 控制台品牌 |

登录示例：

```bash
TOKEN=$(curl -s -X POST http://127.0.0.1:8088/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' \
  | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')

curl -s http://127.0.0.1:8088/api/v1/dashboard -H "Authorization: Bearer $TOKEN"
```

---

### 配置参考

| Key | 默认 | 说明 |
|-----|------|------|
| `server.port` | `8088` | HTTP（API + SPA） |
| `server.ui_dir` | `web/dist` | Vue 构建产物目录 |
| `database.path` | `data/app.db` | 业务 SQLite |
| `redis.enabled` | `true` | **必选** |
| `redis.addr` | `127.0.0.1:6379` | Redis 地址 |
| `redis.key_prefix` | `saa:` | 键前缀 |
| `auth.session_ttl` | `8h` | Bearer 会话 TTL |
| `aggregation.wait_time` | `60s` | 聚合窗口 |
| `notification.cooldown` | `2h` | 重复告警 / Redis 去重 TTL |
| `notification.send_resolved` | `true` | 恢复通知 |
| `history.db_path` | `data/history.db` | 通知历史库 |
| `history.retain_days` | `90` | 历史保留天数 |
| `*.store_path` | `data/*.json` | 仅旧 JSON → DB 一次性迁移 |

---

### 目录结构

```
cmd/main.go                 # 组装根
frontend/                   # Vue3 源码（Vite + Element Plus）
web/dist/                   # 前端构建产物（gitignore，Docker/make 生成）
internal/
  model/                    # GORM 实体
  service/                  # 业务逻辑
  controller/               # HTTP
  router/                   # 路由 + SPA
  middleware/               # CORS / Auth / Perm
  redisx/                   # SessionStore + CooldownStore
  engine/                   # 聚合与增量去重
  alertrule/                # PromQL 评估
  datasource/ target/       # Prometheus 客户端与目标发现
  notifier/ template/       # 通道与模板
  history/                  # 通知历史
  config/                   # YAML + 通知 overlay + 品牌
config/config.example.yaml
docker-compose.yaml         # app + redis
Dockerfile
Makefile
```

### 打包提示（排除前端依赖）

`frontend/node_modules` 约 200MB，勿打进压缩包：

```bash
# 推荐：只打 git 已跟踪文件
git archive -o ../alarm-noise-reduction.zip HEAD

# 或 zip 排除
zip -r ../alarm-noise-reduction.zip . \
  -x '*/node_modules/*' -x '*/.git/*' -x '*/frontend/dist/*' -x '*/web/dist/*' -x '*/data/*'
```

对方解压后：`cd frontend && npm ci`，再 `make build-frontend`。

---

## English

**Smart Alert Aggregator** is a Prometheus-oriented alert aggregation & notification gateway (Feishu / DingTalk / WeCom). Alertmanager is optional.

### Refactor highlights

- **Vue 3 SPA** (`frontend/`) replaces the old static `web/static` console
- **MVC-ish Go layout**: `router` → `controller` → `service` → `model` (GORM SQLite)
- **Redis required**: bearer sessions (default **8h**) + notify cooldown keys
- **Delta notify**: within cooldown, already-notified sites are stripped; only **new** targets are sent
- Docker Compose runs **app + Redis**

### Quick start

```bash
cp config/config.example.yaml config/config.yaml
# start Redis on 127.0.0.1:6379
make build-frontend
go run ./cmd -config config/config.yaml
```

Or: `docker compose up -d --build` → http://localhost:8088/ (`admin` / `admin123`).

See the Chinese sections above for full API, config, and layout details.
