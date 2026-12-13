## 前后端 API 设计

[OpenAPI 入口](./api/openapi.yaml) 按业务资源汇总接口。各模块契约定义操作权限、请求参数和响应结构，通信约定见[概要设计 §4](./high_level_design.md#4-接口设计)。

| 模块 | 契约 | 主要操作 |
| --- | --- | --- |
| 身份与成员 | [会话](./api/auth.yaml)、[成员](./api/members.yaml) | 登录、读取会话和注销。Admin 可创建或停用成员、分配角色 |
| 节点与基线 | [节点](./api/nodes.yaml)、[基线](./api/manifests.yaml) | 所有登录角色可查节点摘要，Admin 可查详情、注册节点、测试连通性和移除节点。基线支持校验、保存、试运行、激活和调度查询 |
| 健康概览与故障 | [事件](./api/incidents.yaml)、[告警入口](./api/links.yaml) | 查看健康概览、故障详情和诊断轨迹。Operator 和 Admin 可重新诊断、接手和人工结案 |
| 诊断设置与对话 | [模型策略](./api/settings.yaml)、[排障对话](./api/chat.yaml) | 配置模型与限制，提交问题、追问和查看会话历史 |
| 修复与执行 | [计划](./api/plans.yaml)、[执行查询](./api/incidents.yaml)、[隔离核查](./api/reviews.yaml) | 审阅、微调、驳回或批准计划，查询执行结果、提交隔离核查证据 |
| 长期记忆 | [记忆](./api/memory.yaml) | 检索、编辑或归档有效记忆，审阅、确认或丢弃草案 |
| 监控 | [指标](./api/monitoring.yaml) | Prometheus 通过 `GET /metrics` 抓取 OpenMetrics 文本 |

### 通信与响应

Web 控制台通过同源 HTTP 请求访问 `/api/v1` 下的业务接口。登录成功后，服务端通过 `Set-Cookie` 设置带 `HttpOnly` 属性的 `session_id` Cookie，建议附带 `SameSite=Lax`。浏览器自动携带 Cookie，服务端据此识别用户和角色。

业务接口的预期结果均返回 HTTP 200。JSON 响应包含整数 `code` 和对象 `data`。成功时 `data` 承载操作结果，失败时必须提供脱敏提示 `data.message`。需要区分处理时可附带 `data.reason`，取值由前后端在实现时约定。

| `code` | 含义 |
| --- | --- |
| 200 | 操作成功 |
| 400 | 参数错误、校验失败、版本或状态冲突等业务错误 |
| 403 | 身份验证失败或权限不足，越权请求记入审计日志 |
| 404 | 资源不存在 |
| 500 | 服务端错误 |

### 请求约定

- JSON 字段采用 `snake_case`，资源 ID 和幂等请求 ID 使用 UUID 字符串，时间使用 UTC Unix 毫秒。
- 接口路径固定。读请求通过查询参数传递标识和筛选条件，写请求通过 JSON 请求体传参。
- 涉及版本校验的操作须提交所审版本 `version` 或模块指定的版本字段。
- 已受理的请求使用相同 `request_id` 和原参数重试时直接返回原受理结果，具体前置校验见各模块契约。
- 前端轮询相应的 `GET` 接口获取排障对话、故障和执行进展。
