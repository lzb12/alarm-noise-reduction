# Smart Alert Aggregator Gateway

[中文](#中文) | [English](#english)

---

## 中文

### 这个组件是做什么的？

**Smart Alert Aggregator（智能聚合告警）** 是面向 Prometheus 的 **告警聚合与通知网关**。

**不再强依赖 Alertmanager**：可直接对接 Prometheus 数据源，在控制台用 PromQL 自建 / 导入告警规则并评估；也可继续接收 Alertmanager Webhook（可选兼容）。

核心目标只有一件事：

> 把碎片化、易刷屏的告警按规则智能合并，再发到飞书 / 钉钉 / 企业微信，减少告警噪音。

#### 解决什么问题？

生产里常见「告警风暴」：

| 场景 | 常见原始行为 | 本组件处理后 |
|------|-------------|--------------|
| 入口异常，几十个域名同时探测失败 | 每个域名一条消息，刷屏几十条 | 按 `alertname` 合并成 **1 条**，列出影响主机 |
| 同一规则在多台机器触发（如 OOM、内存压力） | 每台机器一条 | 合并为一条，展示全部实例 |
| 同一组 firing 告警反复触发通知 | 持续重复推送 | `cooldown` 冷却期内抑制重复 |
| 告警恢复 | 默认不通知或噪音大 | 可发送绿色 **Resolved** 恢复通知 |

#### 在架构里的位置

推荐路径（无需 Alertmanager）：

```
Prometheus  ←── PromQL 评估 / 导入规则
    │
Smart Alert Aggregator  ← 本组件：规则 + 聚合 + 降噪 + 通知 + Web 控制台
    │
飞书 / 钉钉 / 企业微信
```

可选兼容（已有 Alertmanager 时可并存）：

```
Prometheus → Alertmanager → Webhook → Smart Alert Aggregator → 飞书 / 钉钉 / 企微
```

#### 核心能力

- **Prometheus 数据源**：添加 / 测试连通，无需经过 Alertmanager
- **告警规则（夜莺风格）**：自建 PromQL 规则，或从 Prometheus `/api/v1/rules` 导入并周期评估；支持按分组筛选与批量启停/删除
- **业务分组**：规则、通知通道、用户/角色授权均可按分组隔离
- **可选**接收标准 Alertmanager Webhook：`POST /api/v1/webhook/alertmanager`
- **按 `alertname` 聚合**（同一规则多实例合并为一条）
- 防抖等待窗口（`wait_time` / `max_wait`），错峰到达的告警也能合并
- **重复告警抑制**（全局 `notification.cooldown`，规则可单独覆盖）
- **恢复通知**（`send_resolved`；若走 Alertmanager，需其同时打开 `send_resolved: true`）
- **Web 控制台**：登录鉴权 + RBAC，密码加盐 MD5 存储，支持本人改密与管理员重置
- **按时间段屏蔽告警**：快捷时长或自定义起止时间，匹配规则在窗口内不推送
- 统一通知模板（集群、级别、标签、触发值、描述等）
- 飞书卡片 / 钉钉 / 企业微信机器人，失败自动重试

#### 非目标（本组件不做）

- 完整替代 Prometheus 生态里的 Silence / Routing 体系（控制台「屏蔽」只抑制本组件下游通知）
- OAuth / LDAP / SSO（控制台为本地账号 RBAC）
- Kubernetes 拓扑 / AI 根因 / 自动修复

---

## English

### What is this component for?

**Smart Alert Aggregator** is a Prometheus-oriented **alert aggregation and notification gateway**.

**Alertmanager is optional.** You can connect Prometheus datasources directly, create or import PromQL alert rules in the UI, and evaluate them locally — or keep receiving Alertmanager webhooks for compatibility.

Its core job:

> Aggregate noisy, fragmented alerts by rule, then deliver clean notifications to Feishu (Lark) / DingTalk / WeCom.

#### Problems it solves

| Scenario | Typical raw behavior | With this gateway |
|----------|----------------------|-------------------|
| Edge / CDN failure: dozens of domains fail probes | One chat message per domain | **One** message keyed by `alertname`, listing affected hosts |
| Same rule fires on many hosts (OOM, memory pressure, …) | One message per host | One aggregated message with all instances |
| The same firing set keeps re-notifying | Notification spam | Suppressed during `cooldown` if no new instances |
| Alert recovery | Often missing or noisy | Optional green **Resolved** notifications |

#### Where it sits in the stack

Recommended (no Alertmanager):

```
Prometheus  ←── PromQL eval / import rules
    │
Smart Alert Aggregator  ← rules + aggregate + denoise + notify + Web UI
    │
Feishu / DingTalk / WeCom
```

Optional compatibility path:

```
Prometheus → Alertmanager → Webhook → Smart Alert Aggregator → Feishu / DingTalk / WeCom
```

#### Key capabilities

- **Prometheus datasources**: add / test connectivity without Alertmanager
- **Alert rules (Nightingale-style)**: custom PromQL rules, or import from Prometheus `/api/v1/rules` and evaluate on an interval
- **Optional** Alertmanager webhook: `POST /api/v1/webhook/alertmanager`
- **Aggregate by `alertname`** (same rule, many instances → one notice)
- Debounced wait window (`wait_time` / `max_wait`) so staggered alerts still merge
- **Repeat suppression** via `notification.cooldown`
- **Recovery notifications** (`send_resolved`; if using Alertmanager, it must also set `send_resolved: true`)
- **Web console** with login + RBAC, business groups, salted-MD5 passwords
- Alert rules with group filter and batch enable/disable/delete
- Per-group notification channels (fallback to global)
- **Time-window mute**: preset durations or custom start/end; matched alerts are not pushed
- Unified template (cluster, severity, labels, value, description)
- Feishu card / DingTalk / WeCom bots with retries

#### Non-goals

- Fully replacing Prometheus Silence / Routing (UI mute only blocks this gateway’s downstream notify)
- OAuth / LDAP / SSO (local account RBAC only)
- K8s topology / AI RCA / auto-remediation

---

## Build

Requires Go 1.24+.

```bash
make build          # current platform → dist/smart-alert-aggregator
make build-linux    # linux-amd64 / linux-arm64
make build-all
```

Or:

```bash
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" \
  -o dist/smart-alert-aggregator-linux-amd64 ./cmd
```

---

## Quick start

### 1. Config

仓库只提交示例配置。本地请复制后填写真实 webhook（`config/config.yaml` 已被 gitignore）：

```bash
cp config/config.example.yaml config/config.yaml
```

编辑 `config/config.yaml`：

```yaml
notification:
  cluster: default
  cooldown: 1h            # repeat suppression window
  send_resolved: true     # recovery notifications
  channels:
    feishu:
      enabled: true
      webhook_url: https://open.feishu.cn/open-apis/bot/v2/hook/xxxx

mute:
  store_path: data/mutes.json   # 屏蔽规则持久化路径
```

### 2. Binary + systemd (recommended for production)

```bash
sudo useradd -r -s /usr/sbin/nologin smart-alert || true
sudo mkdir -p /opt/smart-alert-aggregator/config /opt/smart-alert-aggregator/data

sudo cp dist/smart-alert-aggregator-linux-amd64 /opt/smart-alert-aggregator/smart-alert-aggregator
sudo chmod +x /opt/smart-alert-aggregator/smart-alert-aggregator
sudo cp config/config.yaml /opt/smart-alert-aggregator/config/config.yaml
sudo chown -R smart-alert:smart-alert /opt/smart-alert-aggregator

sudo cp deploy/smart-alert-aggregator.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now smart-alert-aggregator
```

```bash
sudo systemctl status smart-alert-aggregator
journalctl -u smart-alert-aggregator -f
curl http://localhost:8088/healthz
```

### 3. Docker (no Compose plugin)

```bash
docker rm -f smart-alert-aggregator 2>/dev/null || true
docker build -t smart-alert-aggregator:latest .
docker run -d \
  --name smart-alert-aggregator \
  --user root \
  --restart unless-stopped \
  -p 8088:8088 \
  -v "$PWD/config/config.yaml:/app/config/config.yaml:ro" \
  -v "$PWD/data:/app/data" \
  smart-alert-aggregator:latest
```

> 容器以 **root** 运行，避免挂载的 `./data` 因属主不是 uid 1000 而写失败。Web「通知方式」写入 `data/notification.yaml`；`config.yaml` 可只读。

If you have Compose V2 (`docker compose` with a space):

```bash
docker rm -f smart-alert-aggregator 2>/dev/null || true
docker compose up -d --build --force-recreate
```

> Note: legacy `docker-compose` (hyphen) + new Docker Engine often fails with `'ContainerConfig'`. Prefer `docker build`/`docker run` or Compose V2.

### 4. Local run

```bash
cp config/config.example.yaml config/config.yaml   # first time
go run ./cmd -config config/config.yaml
```

打开控制台：<http://127.0.0.1:8088/>

### 5. 推荐：控制台接入 Prometheus（无需 Alertmanager）

建议按下面顺序操作：

1. 登录控制台（默认 `admin` / `admin123`，登录后点右上角 **修改密码**）
2. **业务分组**：按团队/业务创建分组（系统自带「默认分组」）
3. **通知方式**：作用域选「全局默认」或某个分组，分别配置飞书 / 钉钉 / 企微  
   - 分组未配置启用通道时，自动回退到全局通道
4. **数据源**：添加 Prometheus URL 并「测试连接」
5. **告警规则**：新建 PromQL，或「从 Prometheus 导入」并选择目标分组；启用后按 `alert_rule.eval_interval` 评估并通知
6. （可选）**用户 / 角色**：给账号勾选可访问的业务分组，实现按组授权

### 6. 可选：Alertmanager Webhook

若环境里已有 Alertmanager，仍可把 webhook 指到本服务：

```yaml
receivers:
  - name: smart-aggregator
    webhook_configs:
      - url: http://<aggregator-host>:8088/api/v1/webhook/alertmanager
        send_resolved: true   # required for recovery notifications via AM

route:
  receiver: smart-aggregator
```

Examples: `http://127.0.0.1:8088/api/v1/webhook/alertmanager`

---

## Web 控制台

启动服务后访问 <http://127.0.0.1:8088/> ，未登录会跳转到 `/login.html`。

**默认管理员**：`admin` / `admin123`（首次启动自动写入 `data/auth.json`，请尽快修改密码）。

密码以 **加盐 MD5** 存储（格式 `md5$<salt>$<hash>`），不存明文。旧 bcrypt 哈希登录成功后会自动升级。

| 页面 | 权限 | 功能 |
|------|------|------|
| 活跃告警 | `page.alerts` | 查看 firing 告警，一键创建屏蔽 |
| 屏蔽规则 | `page.mutes` | 查看 / 创建 / 解除屏蔽 |
| 通知方式 | `page.channels` | 全局或按分组编辑通道（保存到 `data/notification.yaml` 或分组配置） |
| 通知历史 | `page.history` | 通知 / 屏蔽 / 抑制 / 恢复事件 |
| 数据源 | `page.datasources` | 添加 / 编辑 / 测试 Prometheus 数据源 |
| 即时查询 | `page.query` | 自定义 PromQL 查询并查看图表 / 表格 |
| 告警规则 | `page.rules` | 自建 / 导入规则；按分组筛选；批量启停 / 删除 |
| 业务分组 | `page.groups` | 创建分组，管理分组维度的规则与通道归属 |
| 用户 | `page.users` | 创建用户、分配角色、分组授权、直授权限、重置密码、启停 |
| 角色 | `page.roles` | 创建角色，勾选页面权限与可访问分组 |

内置角色：`admin`（全部）、`operator`（告警/屏蔽/历史/数据源/规则/查询/分组）、`viewer`（告警/历史/查询）。

`GET /healthz` 与 `POST /api/v1/webhook/alertmanager` **无需登录**（可选 Alertmanager 推送）。其余 `/api/v1/*` 需 `Authorization: Bearer <token>`。

### 使用说明（按功能）

#### 1. 修改密码

- **本人改密**：登录后右上角 **修改密码**（需原密码，新密码至少 6 位）
- **管理员重置**：用户管理 → 编辑用户 → 填写新密码并确认（留空则不改）

#### 2. 业务分组

1. 打开 **业务分组** → **新建分组**
2. 告警规则创建 / 导入时选择该分组
3. **通知方式** 的「编辑范围」切到该分组，配置专属 webhook  
4. 用户或角色勾选「可访问业务分组」；**不勾选 = 不限制（可见全部）**

用户实际可见的分组 = 用户直授分组 ∪ 其角色上的分组。两边都为空时，视为可访问全部分组。

#### 3. 告警规则

1. **新建**：选数据源、分组、PromQL、级别、`for`；冷却留空则用全局 cooldown  
2. **导入**：选数据源与目标分组 → 拉取 Prometheus `/api/v1/rules` → 勾选导入（建议先停用再逐条启用）  
3. **筛选**：按分组 / 启用状态 / 关键词过滤  
4. **批量**：勾选后批量启用、停用、删除；也可先筛选到某一分组，用「停用本分组」「删除本分组规则」

规则评估命中后会带上 `saa_group_id`，通知优先走该分组通道，否则回退全局。

#### 4. 通知方式与冷却

- **全局默认**：集群名、cooldown、是否发恢复、飞书/钉钉/企微  
- **按分组**：仅配置三通道；未启用有效 webhook 时回退全局  
- 控制台 cooldown 可选 2h / 4h / 8h / 16h 或自定义（如 `30m`）  
- 单条规则可设独立冷却，覆盖全局

#### 5. 按时间段屏蔽

创建屏蔽时可选择：

- **快捷时长**：1 小时 / 4 小时 / 12 小时 / 1 天 / 7 天 / 永久
- **自定义时间段**：指定开始、结束时间（可预约未来生效）

匹配条件支持 `alertname`、`hostname`、`instance`（可组合）。规则持久化到 `mute.store_path`（默认 `data/mutes.json`），进程重启后仍生效。

生效窗口内匹配到的告警**不会推送到**飞书 / 钉钉 / 企微（不等同于 Alertmanager Silence）。

---

## Repeat alerts & recovery

| Setting | Where | Default | Meaning |
|---------|-------|---------|---------|
| `notification.cooldown` | `config/config.yaml` | `1h` | **Repeat suppression.** Same `alertname` is not re-sent within this window unless new instances appear |
| `notification.send_resolved` | `config/config.yaml` | `true` | Send **recovery** notifications |
| Alertmanager `send_resolved` | Alertmanager config | `true` if using AM | Only needed when alerts arrive via Alertmanager webhook |

```yaml
notification:
  cluster: default
  cooldown: 1h          # e.g. 30m / 2h
  send_resolved: true
```

Recovery messages use `S1/S2 Resolved`, a green Feishu card, and “告警已恢复”.

---

## API

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| GET | `/` | — | Web 控制台 |
| GET | `/login.html` | — | 登录页 |
| GET | `/healthz` | 公开 | Health check |
| POST | `/api/v1/webhook/alertmanager` | 公开 | Alertmanager webhook |
| POST | `/api/v1/auth/login` | 公开 | 登录，返回 Bearer token |
| POST | `/api/v1/auth/logout` | 登录 | 注销会话 |
| GET | `/api/v1/auth/me` | 登录 | 当前用户与权限、可访问分组 |
| POST | `/api/v1/auth/password` | 登录 | 修改当前用户密码 |
| GET | `/api/v1/permissions` | `page.users`/`page.roles` | 可勾选权限目录 |
| GET/POST | `/api/v1/users` | `page.users` | 用户列表 / 创建 |
| PUT/DELETE | `/api/v1/users/:id` | `page.users` | 更新（含重置密码、分组）/ 删除用户 |
| GET/POST | `/api/v1/roles` | `page.roles`（GET 亦允许 `page.users`） | 角色列表 / 创建 |
| PUT/DELETE | `/api/v1/roles/:id` | `page.roles` | 更新 / 删除角色 |
| GET/POST | `/api/v1/groups` | `page.groups` 等 | 业务分组列表 / 创建 |
| PUT/DELETE | `/api/v1/groups/:id` | `page.groups` | 更新 / 删除分组 |
| GET/PUT | `/api/v1/groups/:id/channels` | `page.channels`/`page.groups` | 分组通知通道 |
| GET | `/api/v1/dashboard` | `page.alerts` | 概览 |
| GET | `/api/v1/alerts/active` | `page.alerts` | 活跃告警 |
| GET | `/api/v1/alerts/history` | `page.history` | 通知历史（SQLite 持久化，支持 `limit`/`offset`） |
| GET/POST | `/api/v1/mutes` | `page.mutes` | 屏蔽列表 / 创建 |
| DELETE | `/api/v1/mutes/:id` | `page.mutes` | 解除屏蔽 |
| GET/PUT | `/api/v1/settings/notification` | `page.channels` | 全局通知设置 |
| GET/POST | `/api/v1/datasources` | `page.datasources` | Prometheus 数据源列表 / 添加 |
| PUT/DELETE | `/api/v1/datasources/:id` | `page.datasources` | 更新 / 删除数据源 |
| POST | `/api/v1/datasources/test` | `page.datasources` | 测试未保存的连接参数 |
| POST | `/api/v1/datasources/:id/test` | `page.datasources` | 测试已保存数据源 |
| GET | `/api/v1/datasources/:id/rules` | `page.rules` | 拉取 Prometheus 告警规则 |
| POST | `/api/v1/query` | `page.query` | Instant / Range PromQL 查询 |
| GET/POST | `/api/v1/alert-rules` | `page.rules` | 规则列表 / 创建 |
| PUT/DELETE | `/api/v1/alert-rules/:id` | `page.rules` | 更新 / 删除规则 |
| POST | `/api/v1/alert-rules/:id/enabled` | `page.rules` | 启用 / 停用单条 |
| POST | `/api/v1/alert-rules/batch` | `page.rules` | 批量 delete / enable / disable（可按 `ids` 或 `group_id`） |
| POST | `/api/v1/alert-rules/import` | `page.rules` | 从 Prometheus 导入到指定分组 |
| POST | `/api/v1/aggregator/flush` | `aggregator.flush` | 立刻刷出缓冲 |

### 登录示例

```bash
TOKEN=$(curl -s -X POST http://127.0.0.1:8088/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')

curl -s http://127.0.0.1:8088/api/v1/dashboard -H "Authorization: Bearer $TOKEN"
```

### 创建屏蔽示例

快捷时长：

```bash
curl -X POST http://127.0.0.1:8088/api/v1/mutes \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"alertname":"NodeDown","reason":"维护","duration":"4h"}'
```

自定义时间段：

```bash
curl -X POST http://127.0.0.1:8088/api/v1/mutes \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "alertname":"ProbeFailed",
    "reason":"错峰窗口",
    "starts_at":"2026-07-16T22:00:00+08:00",
    "expires_at":"2026-07-17T06:00:00+08:00"
  }'
```

永久屏蔽：省略 `duration` 与 `expires_at`。

---

## Configuration reference

| Key | Default | Description |
|-----|---------|-------------|
| `server.port` | `8088` | HTTP port |
| `mute.store_path` | `data/mutes.json` | Mute rules persistence file |
| `auth.store_path` | `data/auth.json` | Users / roles / sessions |
| `auth.session_ttl` | `168h` | Bearer session lifetime |
| `datasource.store_path` | `data/datasources.json` | Prometheus data sources |
| `alert_rule.store_path` | `data/alert_rules.json` | Custom / imported PromQL alert rules |
| `alert_rule.eval_interval` | `15s` | How often enabled rules are evaluated |
| `group.store_path` | `data/groups.json` | Business groups + per-group channels |
| `history.db_path` | `data/history.db` | Alert history SQLite database |
| `history.retain_days` | `90` | Auto-delete history older than N days |
| `aggregation.wait_time` | `30s` | Debounce idle time before flush |
| `aggregation.max_wait` | `90s` | Max wait from first alert in a window |
| `notification.cluster` | `default` | Cluster name in the template |
| `notification.cooldown` | `1h` | Repeat suppression per `alertname` |
| `notification.send_resolved` | `true` | Enable recovery notifications |
| `notification.max_items` | `10` | Max listed items in one message |
| `notification.retry.count` | `3` | Notify retry count |
| `notification.retry.interval` | `5s` | Retry interval |

---

## Project layout

```
cmd/main.go
internal/
  api/         # dashboard, mute, notification, auth/RBAC, datasources, alert rules, groups
  auth/        # users, roles, sessions, middleware, salted-MD5 password
  history/     # alert history SQLite store
  datasource/  # Prometheus data sources
  alertrule/   # PromQL alert rules store + evaluator
  group/       # business groups + per-group notification channels
  webhook/     # optional Alertmanager webhook receiver
  alert/       # models & parsing
  engine/      # buffer, analyze, severity, cooldown, mute hook
  mute/        # time-window mute store
  notifier/    # Feishu / DingTalk / WeCom
  template/    # notification templates
  config/      # config loader + notification overlay
web/           # embedded Web UI (go:embed)
config/config.example.yaml
deploy/smart-alert-aggregator.service
Dockerfile
docker-compose.yaml
Makefile
```
