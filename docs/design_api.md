## 前后端 API 设计

[OpenAPI 入口](./api/openapi.yaml) 按控制台页面使用的业务资源组织。模块文件描述各操作、参数、权限及响应。

| 模块 | 契约 | 主要操作 |
| --- | --- | --- |
| 身份与成员 | [会话](./api/auth.yaml)、[成员](./api/members.yaml) | 登录、读取会话、注销，管理员创建、停用成员并分配角色 |
| 节点与基线 | [节点](./api/nodes.yaml)、[基线](./api/manifests.yaml) | 所有登录角色查看节点摘要，Admin 查看详情、注册、测试和移除节点。基线支持校验、保存、试运行、激活和调度查询 |
| 健康概览与故障 | [事件](./api/incidents.yaml)、[告警入口](./api/links.yaml) | 首页汇总、故障详情、诊断轨迹，Operator 和 Admin 可重新诊断、接手和人工结案 |
| 诊断设置与对话 | [模型策略](./api/settings.yaml)、[排障对话](./api/chat.yaml) | 配置模型与限制，提交自然语言问题、读取答复与会话历史 |
| 修复与执行 | [计划](./api/plans.yaml)、[执行查询](./api/incidents.yaml)、[隔离核查](./api/reviews.yaml) | 审阅、微调、驳回、批准，读取执行结果及提交核查证据 |
| 长期记忆 | [记忆](./api/memory.yaml) | 检索有效记忆，审阅草案、确认或丢弃、编辑或归档 |
| 指标 | [监控](./api/monitoring.yaml) | Prometheus 抓取指标 |

### 通信与响应

Web 控制台通过 `/api/v1` 下的 REST 接口交换 JSON，按业务资源组织路径。客户端先判断 HTTP 请求是否完成，再读取响应体中的整数 `code` 和对象 `data`。

Web 控制台通过同源 HTTP 请求访问控制面。登录成功后，服务端通过 `Set-Cookie` 设置带 `HttpOnly` 属性的 `session_id` Cookie，建议附带 `SameSite=Lax`。浏览器在后续 API 请求中自动携带 Cookie，服务端根据会话确定用户和角色。

| 场景 | HTTP 状态 | 响应内容 |
| --- | --- | --- |
| 业务操作成功 | 200 | `code` 为 200，`data` 承载该操作的结果 |
| 参数错误、校验失败、版本或状态冲突等业务错误 | 200 | `code` 为 400 |
| 身份验证失败或权限不足 | 200 | `code` 为 403，越权请求记入审计日志 |
| 资源不存在 | 200 | `code` 为 404 |
| 服务端错误 | 200 | `code` 为 500 |
| Prometheus 抓取指标 | 200（成功时） | `GET /metrics` 返回 OpenMetrics 文本，位于业务 API 前缀之外 |

业务错误的 `data.message` 必填，提供可直接展示的脱敏提示。可选的 `data.reason` 供前端区分处理，具体取值由前后端在实现时约定。

批准修复计划时，服务端先校验所审版本及当前状态，在同一 SQLite 事务内记录审批和后台执行任务。审批受理后，前端根据后续执行状态和基线复检结果展示修复进展。

### 标识、版本与查询

JSON 字段采用 `snake_case`，资源 ID 与幂等请求 ID 使用 UUID 字符串，时间使用 UTC Unix 毫秒。计划状态与执行阶段分别返回。若全部动作已执行但复检仍观察到漂移，执行阶段为 `VerificationFailed`，事件状态为 `Escalated`，用户可显式发起重新诊断。

入口路径固定，标识均使用原始 UUID。告警消息中的 `GET /i?incident_id=<uuid>` 通过 HTTP 302 跳转至同源 `/incidents?incident_id=<uuid>`，原样保留查询参数中的 UUID。详情页再使用当前会话获取详情。

读取请求用 query 参数的 schema 描述标识或筛选条件，例如 `GET /api/v1/plans/detail?plan_id=<uuid>`。写请求直接提交到固定业务路径，例如 `POST /api/v1/plans/approve`。请求体用 OpenAPI `allOf` 组合目标计划、版本和幂等标识，线上发送一个扁平 JSON 对象。

已受理的请求使用相同 `request_id` 和原参数重试时直接返回原受理结果，具体前置校验见各模块契约。

确认记忆草案时校验所审草案版本，默认作为独立记忆新增。审阅者选择复用或替代时，须指定一条有效记忆并提交所审版本。该目标的状态或版本已变化时，返回冲突供重新审阅。

依据见[概要设计](./high_level_design.md#4-接口设计)、[SRS 变更记录](./srs_change_record.md)及[数据库接口协同清单](https://github.com/crane-fog/SE-Proj/blob/design/database/docs/design_database.md#L381-L396)。

### SSH 节点首次纳管与指纹变化

依据 [#42 的维护者回复](https://github.com/crane-fog/SE-Proj/issues/42#issuecomment-7613534880)，首次纳管采用首次信任（TOFU），假定注册时的网络和目标地址可信。管理员调用 `POST /api/v1/nodes` 时，控制面从 SSH 握手取得主机公钥，计算指纹，在注册成功时保存为该 `node_id` 的可信指纹。管理员无需提供指纹或 `known_hosts`。

此后每次建立 SSH 连接，都须在用户认证和命令执行前比对已登记指纹。发现变化时，控制面保留原指纹，将该节点标为离线并中止其所有远程操作，包括连通性测试、基线试运行、定时探测、诊断和修复。已排队的任务不得下发，运行中的任务停止后续步骤。超时重试或再次测试均不能解除阻断，其他节点不受影响。

健康首页根据 `GET /api/v1/overview` 的 `host_key_mismatch_node_ids` 提示哪些节点因指纹变化而停止操作。[节点列表](./api/nodes.yaml)用 `host_key_mismatch` 区分指纹变化与普通离线。[监控端点](./api/monitoring.yaml)为受影响的节点持续输出 `node_ssh_host_key_mismatch{node_id="…"} 1`，供 Prometheus 告警。

即使是预期内的重装或换机，管理员也须先核实目标主机安全，再移除旧节点并重新注册。新登记分配新的 `node_id`，按首次信任记录当前指纹。旧节点的事件和审计记录仍归旧 ID，旧任务不能转到新节点继续执行。

### 待确认

排障对话及故障详情的 SSE 订阅留待确定。
