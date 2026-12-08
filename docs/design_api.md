## 前后端 API 设计

[OpenAPI 入口](./api/openapi.yaml) 按控制台页面使用的业务资源组织。模块文件描述各操作、参数、权限及响应。

| 模块 | 契约 | 主要操作 |
| --- | --- | --- |
| 身份与成员 | [会话](./api/auth.yaml)、[成员](./api/members.yaml) | 宿主登录、读取会话、注销；管理员创建、停用成员并分配角色 |
| 节点与基线 | [节点](./api/nodes.yaml)、[基线](./api/manifests.yaml) | 注册、连通测试、移除；校验 YAML、保存草稿、试运行、激活和查询调度状态 |
| 健康概览与故障 | [事件](./api/incidents.yaml)、[告警入口](./api/links.yaml) | 首页汇总、故障详情、诊断轨迹、重新诊断和人工接手 |
| 诊断设置与对话 | [模型策略](./api/settings.yaml)、[排障对话](./api/chat.yaml) | 配置模型与限制，提交自然语言问题、读取答复与会话历史 |
| 修复与执行 | [计划](./api/plans.yaml)、[执行查询](./api/incidents.yaml)、[隔离核查](./api/reviews.yaml) | 审阅、微调、驳回、批准，读取执行结果及提交核查证据 |
| 长期记忆 | [记忆](./api/memory.yaml) | 检索有效记忆，审阅草案、确认或丢弃、编辑或归档 |
| 指标 | [监控](./api/monitoring.yaml) | Prometheus 抓取指标 |

### 通信与响应

Web 控制台通过 `/api/v1` 下的 REST 接口交换 JSON，按业务资源组织路径。客户端先判断 HTTP 请求是否完成，再读取响应体中的整数 `code` 和对象 `data`。

页面通过 JSB 请求宿主代发控制面请求。宿主的 HTTP 客户端保存登录响应下发的 HttpOnly `session_id` Cookie，在对应控制面作用域内自动携带。桥接只向页面返回业务结果，Cookie 和 `Set-Cookie` 响应头保留在宿主。服务端根据会话确定当前用户和角色。

| 场景 | HTTP 状态 | 响应内容 |
| --- | --- | --- |
| 业务操作成功 | 200 | `code` 为 200，`data` 承载该操作的结果 |
| 未登录访问受保护资源或当前角色无权执行 | 200 | `code` 为 403，服务端记录审计事件 |
| Prometheus 抓取指标 | 200（成功时） | `GET /metrics` 返回 OpenMetrics 文本，位于业务 API 前缀之外 |

批准修复计划时，服务端先校验所审版本及当前状态，在同一 SQLite 事务内记录审批和后台执行任务。审批受理后，前端根据后续执行状态和基线复检结果展示修复进展。

### 标识、版本与查询

JSON 字段采用 `snake_case`，资源 ID 与幂等请求 ID 使用 UUID 字符串，时间使用 UTC Unix 毫秒。计划状态与执行阶段分别返回。若全部动作已执行但复检仍观察到漂移，执行阶段为 `VerificationFailed`，事件状态为 `Escalated`，用户可显式发起重新诊断。

入口路径固定，标识均使用原始 UUID。告警消息中的 `GET /i?incident_id=<uuid>` 通过 HTTP 302 跳转至同源 `/incidents?incident_id=<uuid>`，原样保留查询参数中的 UUID。宿主再使用当前会话获取详情。

读取请求用 query 参数的 schema 描述标识或筛选条件，例如 `GET /api/v1/plans/detail?plan_id=<uuid>`。写请求直接提交到固定业务路径，例如 `POST /api/v1/plans/approve`。请求体用 OpenAPI `allOf` 组合目标计划、版本和幂等标识，线上发送一个扁平 JSON 对象。

批准、激活基线及驳回重规划携带稳定的 `request_id`。重试使用同一标识及原参数，返回原受理结果；相同标识与不同参数的组合构成冲突。计划操作绑定所审计划及版本；基线激活绑定基线版本和有效试运行记录；确认草案时校验草案版本，以及存在关联记忆时用户所审的旧记忆版本。批准成功返回 `execution_id`，供客户端读取执行进展。

依据见[概要设计](./high_level_design.md#4-接口设计)、[SRS v1.2 变更记录](./srs_change_record.md#v12)及[数据库接口协同清单](https://github.com/crane-fog/SE-Proj/blob/design/database/docs/design_database.md#L381-L396)。

### 待确认

首次纳管时用于核验 SSH 主机身份的可信来源，以及主机密钥变更后的处理，见[讨论 #42](https://github.com/crane-fog/SE-Proj/issues/42)。其余业务错误码、排障对话及故障详情的 SSE 订阅、普通非隔离事件的人工结案权限留待确定。
