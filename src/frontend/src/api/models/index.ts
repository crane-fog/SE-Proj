/* tslint:disable */
/* eslint-disable */
/**
 * @type ActivateManifest200Response
 * 
 * @export
 */
export type ActivateManifest200Response = ActivateManifest200ResponseOneOf | BusinessError;
/**
 * 
 * @export
 * @interface ActivateManifest200ResponseOneOf
 */
export interface ActivateManifest200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ActivationResult;
}


/**
 * 
 * @export
 * @interface ActivateManifestRequest
 */
export interface ActivateManifestRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision: number;
}
/**
 * 
 * @export
 * @interface ActivationResult
 */
export interface ActivationResult {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    status: ActivationResultStatusEnum;
    /**
     * 
     */
    schedule_status: ActivationResultScheduleStatusEnum;
    /**
     * 调度注册异常时返回脱敏说明。
     */
    schedule_error?: string | undefined;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
}


/**
 * @export
 */
export const ActivationResultStatusEnum = {
    Draft: 'Draft',
    Active: 'Active',
    Suspended: 'Suspended',
    Deleted: 'Deleted',
} as const;
export type ActivationResultStatusEnum = typeof ActivationResultStatusEnum[keyof typeof ActivationResultStatusEnum];

/**
 * @export
 */
export const ActivationResultScheduleStatusEnum = {
    Pending: 'Pending',
    Ready: 'Ready',
    Failed: 'Failed',
    Stopped: 'Stopped',
} as const;
export type ActivationResultScheduleStatusEnum = typeof ActivationResultScheduleStatusEnum[keyof typeof ActivationResultScheduleStatusEnum];

/**
 * 
 * @export
 * @interface ActiveMemory
 */
export interface ActiveMemory {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    symptom_keywords: Array<string>;
    /**
     * 
     */
    root_cause: string;
    /**
     * 
     */
    remediation_steps: Array<string>;
    /**
     * 
     */
    scope_tags: Array<string>;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    source_incident_id: string;
    /**
     * 
     */
    status: ActiveMemoryStatusEnum;
    /**
     * 经人工确认的复用次数。
     */
    hit_count: number;
    /**
     * 存在最近验证时间时返回。
     */
    last_verified_at?: number | undefined;
}


/**
 * @export
 */
export const ActiveMemoryStatusEnum = {
    Active: 'Active',
} as const;
export type ActiveMemoryStatusEnum = typeof ActiveMemoryStatusEnum[keyof typeof ActiveMemoryStatusEnum];

/**
 * 
 * @export
 * @interface ApprovalReceipt
 */
export interface ApprovalReceipt {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * 
     */
    status: ApprovalReceiptStatusEnum;
    /**
     * 
     */
    phase: ApprovalReceiptPhaseEnum;
    /**
     * 
     */
    incident_status: ApprovalReceiptIncidentStatusEnum;
}


/**
 * @export
 */
export const ApprovalReceiptStatusEnum = {
    Approved: 'Approved',
} as const;
export type ApprovalReceiptStatusEnum = typeof ApprovalReceiptStatusEnum[keyof typeof ApprovalReceiptStatusEnum];

/**
 * @export
 */
export const ApprovalReceiptPhaseEnum = {
    Queued: 'Queued',
} as const;
export type ApprovalReceiptPhaseEnum = typeof ApprovalReceiptPhaseEnum[keyof typeof ApprovalReceiptPhaseEnum];

/**
 * @export
 */
export const ApprovalReceiptIncidentStatusEnum = {
    Executing: 'Executing',
} as const;
export type ApprovalReceiptIncidentStatusEnum = typeof ApprovalReceiptIncidentStatusEnum[keyof typeof ApprovalReceiptIncidentStatusEnum];

/**
 * 
 * @export
 * @interface ApprovePlanRequest
 */
export interface ApprovePlanRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
}
/**
 * @type ApproveRemediationPlan200Response
 * 
 * @export
 */
export type ApproveRemediationPlan200Response = ApproveRemediationPlan200ResponseOneOf | BusinessError;
/**
 * 
 * @export
 * @interface ApproveRemediationPlan200ResponseOneOf
 */
export interface ApproveRemediationPlan200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ApprovalReceipt;
}


/**
 * @type ArchiveActiveMemory200Response
 * 
 * @export
 */
export type ArchiveActiveMemory200Response = ArchiveActiveMemory200ResponseOneOf | BusinessError;
/**
 * 
 * @export
 * @interface ArchiveActiveMemory200ResponseOneOf
 */
export interface ArchiveActiveMemory200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ArchiveActiveMemory200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ArchiveActiveMemory200ResponseOneOfData
 */
export interface ArchiveActiveMemory200ResponseOneOfData {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    status: ArchiveActiveMemory200ResponseOneOfDataStatusEnum;
}


/**
 * @export
 */
export const ArchiveActiveMemory200ResponseOneOfDataStatusEnum = {
    Archived: 'Archived',
} as const;
export type ArchiveActiveMemory200ResponseOneOfDataStatusEnum = typeof ArchiveActiveMemory200ResponseOneOfDataStatusEnum[keyof typeof ArchiveActiveMemory200ResponseOneOfDataStatusEnum];

/**
 * 业务错误使用 HTTP 200，客户端根据 code 区分错误类别。
 * @export
 * @interface BusinessError
 */
export interface BusinessError {
    /**
     * 400 表示参数、校验或版本与状态冲突等业务错误，403 表示身份验证失败或权限不足，404 表示资源不存在，500 表示服务端错误。
     */
    code: BusinessErrorCodeEnum;
    /**
     * 
     */
    data: ErrorData;
}


/**
 * @export
 */
export const BusinessErrorCodeEnum = {
    NUMBER_400: 400,
    NUMBER_403: 403,
    NUMBER_404: 404,
    NUMBER_500: 500,
} as const;
export type BusinessErrorCodeEnum = typeof BusinessErrorCodeEnum[keyof typeof BusinessErrorCodeEnum];

/**
 * 
 * @export
 * @interface ChangeMemoryRequest
 */
export interface ChangeMemoryRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface ChatAccepted
 */
export interface ChatAccepted {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    session_id: string;
    /**
     * 
     */
    status: ChatStatus;
}


/**
 * 
 * @export
 * @interface ChatDetail
 */
export interface ChatDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    session_id: string;
    /**
     * 
     */
    status: ChatStatus;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id?: string | undefined;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id?: string | undefined;
    /**
     * 
     */
    messages: Array<ChatMessage>;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id?: string | undefined;
    /**
     * 
     */
    error_summary?: string | undefined;
}


/**
 * 
 * @export
 * @interface ChatMessage
 */
export interface ChatMessage {
    /**
     * 
     */
    role: ChatMessageRoleEnum;
    /**
     * 
     */
    text: string;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at?: number | undefined;
}


/**
 * @export
 */
export const ChatMessageRoleEnum = {
    User: 'user',
    Assistant: 'assistant',
} as const;
export type ChatMessageRoleEnum = typeof ChatMessageRoleEnum[keyof typeof ChatMessageRoleEnum];


/**
 * Queued 包括首次调度和驳回后的重规划排队。WaitingApproval 表示已提交待审批计划，暂停模型调用和普通追问。
 * @export
 */
export const ChatStatus = {
    ChatQueued: 'Queued',
    ChatRunning: 'Running',
    ChatWaitingApproval: 'WaitingApproval',
    ChatCompleted: 'Completed',
    ChatCancelled: 'Cancelled',
    ChatFailed: 'Failed',
} as const;
export type ChatStatus = typeof ChatStatus[keyof typeof ChatStatus];

/**
 * 
 * @export
 * @interface CommandReview
 */
export interface CommandReview {
    /**
     * 脱敏后的候选命令。
     */
    command: string;
    /**
     * 仅有明确分级时返回。静态检查通过或语义审查异常未得出分级时省略。
     */
    security_level?: CommandReviewSecurityLevelEnum | undefined;
    /**
     * 作出本次判定的审查层。
     */
    review_layer: CommandReviewReviewLayerEnum;
    /**
     * 命令是否通过本次审查。语义审查异常时为 false。通过静态审查的修复计划仍须人工审批。
     */
    allowed: boolean;
    /**
     * allowed 为 false 时提供脱敏后的拒绝原因。
     */
    rejection_reason?: string | undefined;
}


/**
 * @export
 */
export const CommandReviewSecurityLevelEnum = {
    ReadOnly: 'READ_ONLY',
    Mutating: 'MUTATING',
    Destructive: 'DESTRUCTIVE',
} as const;
export type CommandReviewSecurityLevelEnum = typeof CommandReviewSecurityLevelEnum[keyof typeof CommandReviewSecurityLevelEnum];

/**
 * @export
 */
export const CommandReviewReviewLayerEnum = {
    Static: 'Static',
    Llm: 'LLM',
} as const;
export type CommandReviewReviewLayerEnum = typeof CommandReviewReviewLayerEnum[keyof typeof CommandReviewReviewLayerEnum];

/**
 * 
 * @export
 * @interface ConfiguredSettings
 */
export interface ConfiguredSettings {
    /**
     * OpenAI 兼容接口地址。
     */
    endpoint_url: string;
    /**
     * 
     */
    diagnosis_model: string;
    /**
     * 
     */
    reviewer_model: string;
    /**
     * 
     */
    max_turns: number;
    /**
     * 
     */
    max_concurrent_diag: number;
    /**
     * 
     */
    ssh_timeout_sec: number;
    /**
     * 
     */
    max_output_bytes: number;
    /**
     * 自定义脱敏匹配规则组成的 JSON 数组。
     */
    redaction_rules: Array<string>;
    /**
     * 
     */
    configured: boolean;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface ConfirmDraftRequest
 */
export interface ConfirmDraftRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    symptom_keywords?: Array<string> | undefined;
    /**
     * 
     */
    root_cause?: string | undefined;
    /**
     * 
     */
    remediation_steps?: Array<string> | undefined;
    /**
     * 
     */
    scope_tags?: Array<string> | undefined;
    /**
     * 
     */
    decision?: ConfirmDraftRequestDecisionEnum | undefined;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    reviewed_memory_id?: string | undefined;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    reviewed_memory_version?: number | undefined;
}


/**
 * @export
 */
export const ConfirmDraftRequestDecisionEnum = {
    Create: 'Create',
    Reuse: 'Reuse',
    Replace: 'Replace',
} as const;
export type ConfirmDraftRequestDecisionEnum = typeof ConfirmDraftRequestDecisionEnum[keyof typeof ConfirmDraftRequestDecisionEnum];

/**
 * @type ConfirmMemoryDraft200Response
 * 
 * @export
 */
export type ConfirmMemoryDraft200Response = BusinessError | ConfirmMemoryDraft200ResponseOneOf;
/**
 * 
 * @export
 * @interface ConfirmMemoryDraft200ResponseOneOf
 */
export interface ConfirmMemoryDraft200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: MemoryConfirmation;
}


/**
 * 
 * @export
 * @interface ConnectionFailure
 */
export interface ConnectionFailure {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    connected: boolean;
    /**
     * 可显示的脱敏失败原因。
     */
    reason: string;
}
/**
 * @type ConnectionResult
 * 
 * @export
 */
export type ConnectionResult = ConnectionFailure | ConnectionSuccess;
/**
 * 
 * @export
 * @interface ConnectionSuccess
 */
export interface ConnectionSuccess {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    connected: boolean;
    /**
     * 
     */
    hostname: string;
    /**
     * 
     */
    os_version: string;
}
/**
 * 
 * @export
 * @interface CreateMember
 */
export interface CreateMember {
    /**
     * 
     */
    username: string;
    /**
     * 
     */
    password: string;
    /**
     * 
     */
    role: Role;
}


/**
 * @type CreateMember200Response
 * 
 * @export
 */
export type CreateMember200Response = BusinessError | CreateMember200ResponseOneOf;
/**
 * 
 * @export
 * @interface CreateMember200ResponseOneOf
 */
export interface CreateMember200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: Member;
}


/**
 * 
 * @export
 * @interface CreateSessionRequest
 */
export interface CreateSessionRequest {
    /**
     * 
     */
    username: string;
    /**
     * 
     */
    password: string;
}
/**
 * @type DeleteCurrentSession200Response
 * 
 * @export
 */
export type DeleteCurrentSession200Response = BusinessError | DeleteCurrentSession200ResponseOneOf;
/**
 * 
 * @export
 * @interface DeleteCurrentSession200ResponseOneOf
 */
export interface DeleteCurrentSession200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: object;
}


/**
 * 
 * @export
 * @interface DiagnosticStep
 */
export interface DiagnosticStep {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    session_id: string;
    /**
     * 
     */
    step_no: number;
    /**
     * 本轮可向用户展示的脱敏摘要。
     */
    summary?: string | undefined;
    /**
     * 本轮全部工具调用。无工具调用时可省略。
     */
    tool_calls?: Array<DiagnosticToolCall> | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at: number;
}
/**
 * 
 * @export
 * @interface DiagnosticToolCall
 */
export interface DiagnosticToolCall {
    /**
     * 模型返回的工具调用标识，用于关联同一次调用的反馈。
     */
    tool_call_id: string;
    /**
     * 
     */
    tool_name: DiagnosticToolCallToolNameEnum;
    /**
     * 脱敏工具结果或拒绝反馈。计划挂起或批准后直接结束会话时无返回则省略，驳回后恢复时展示脱敏约束。
     */
    redacted_output?: string | undefined;
    /**
     * 记忆检索无命令审查。只读 SSH 返回单条判定，计划提交逐条返回所有候选命令的静态判定，包括被拦截的命令。
     */
    command_reviews?: Array<CommandReview> | undefined;
}


/**
 * @export
 */
export const DiagnosticToolCallToolNameEnum = {
    SearchMemory: 'search_memory',
    ExecReadonlyShell: 'exec_readonly_shell',
    ProposeRemediationPlan: 'propose_remediation_plan',
} as const;
export type DiagnosticToolCallToolNameEnum = typeof DiagnosticToolCallToolNameEnum[keyof typeof DiagnosticToolCallToolNameEnum];

/**
 * @type DiscardMemoryDraft200Response
 * 
 * @export
 */
export type DiscardMemoryDraft200Response = BusinessError | DiscardMemoryDraft200ResponseOneOf;
/**
 * 
 * @export
 * @interface DiscardMemoryDraft200ResponseOneOf
 */
export interface DiscardMemoryDraft200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: DiscardMemoryDraft200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface DiscardMemoryDraft200ResponseOneOfData
 */
export interface DiscardMemoryDraft200ResponseOneOfData {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    status: DiscardMemoryDraft200ResponseOneOfDataStatusEnum;
}


/**
 * @export
 */
export const DiscardMemoryDraft200ResponseOneOfDataStatusEnum = {
    Discarded: 'Discarded',
} as const;
export type DiscardMemoryDraft200ResponseOneOfDataStatusEnum = typeof DiscardMemoryDraft200ResponseOneOfDataStatusEnum[keyof typeof DiscardMemoryDraft200ResponseOneOfDataStatusEnum];

/**
 * @type DryRunManifest200Response
 * 
 * @export
 */
export type DryRunManifest200Response = BusinessError | DryRunManifest200ResponseOneOf;
/**
 * 
 * @export
 * @interface DryRunManifest200ResponseOneOf
 */
export interface DryRunManifest200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: DryRunReport;
}


/**
 * 
 * @export
 * @interface DryRunReport
 */
export interface DryRunReport {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    finished_at: number;
    /**
     * 
     */
    observations: Array<RuleObservation>;
    /**
     * 
     */
    status: DryRunReportStatusEnum;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    valid_until?: number | undefined;
    /**
     * 
     */
    is_converged?: boolean | undefined;
    /**
     * 脱敏的采集失败原因，指出失败项或缺失项。
     */
    error?: string | undefined;
}


/**
 * @export
 */
export const DryRunReportStatusEnum = {
    Succeeded: 'Succeeded',
    Failed: 'Failed',
    Timeout: 'Timeout',
} as const;
export type DryRunReportStatusEnum = typeof DryRunReportStatusEnum[keyof typeof DryRunReportStatusEnum];

/**
 * 
 * @export
 * @interface DryRunRequest
 */
export interface DryRunRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface EditActiveMemoryRequest
 */
export interface EditActiveMemoryRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    remediation_steps: Array<string>;
}
/**
 * 
 * @export
 * @interface ErrorData
 */
export interface ErrorData {
    /**
     * 可直接展示的脱敏错误提示。
     */
    message: string;
    /**
     * 需要前端区分处理时提供的原因标识，由前后端在实现时约定。
     */
    reason?: string | undefined;
}
/**
 * 
 * @export
 * @interface Execution
 */
export interface Execution {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 
     */
    incident_status: IncidentStatus;
    /**
     * 
     */
    phase: ExecutionPhase;
    /**
     * 目标节点当前是否处于隔离状态。
     */
    node_isolated: boolean;
    /**
     * 
     */
    isolation_reason?: string | undefined;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    isolated_execution_id?: string | undefined;
    /**
     * 
     */
    steps: Array<ExecutionStep>;
    /**
     * 
     */
    abort_reason?: string | undefined;
    /**
     * 
     */
    precheck?: Observation | undefined;
    /**
     * 本次执行的复检快照。VerificationFailed 时必须返回，differences 至少包含一条有效漂移差异。无基线时省略。
     */
    verification?: Observation | undefined;
    /**
     * 
     */
    current_seq_no?: number | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at?: number | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    finished_at?: number | undefined;
}



/**
 * 修复执行阶段或终态。接口分别返回计划状态与执行阶段。
 * @export
 */
export const ExecutionPhase = {
    Queued: 'Queued',
    PreChecking: 'PreChecking',
    Running: 'Running',
    Verifying: 'Verifying',
    PreCheckAborted: 'PreCheckAborted',
    ExecutionAborted: 'ExecutionAborted',
    PartialFailed: 'PartialFailed',
    TimeoutUncertain: 'TimeoutUncertain',
    ManualReview: 'ManualReview',
    UncertainClosed: 'UncertainClosed',
    Completed: 'Completed',
    VerificationFailed: 'VerificationFailed',
    VerificationUncertain: 'VerificationUncertain',
} as const;
export type ExecutionPhase = typeof ExecutionPhase[keyof typeof ExecutionPhase];

/**
 * 
 * @export
 * @interface ExecutionReviewHistory
 */
export interface ExecutionReviewHistory {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 
     */
    isolated: boolean;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    incident_version: number;
    /**
     * 存在最新有效同节点及同基线快照时提供。
     */
    latest_probe_id?: string | undefined;
    /**
     * 
     */
    items: Array<ReviewRecord>;
}
/**
 * 
 * @export
 * @interface ExecutionReviewReceipt
 */
export interface ExecutionReviewReceipt {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    review_id: string;
    /**
     * 本次核查受理后，此执行是否仍使节点处于隔离状态。
     */
    isolated: boolean;
    /**
     * 
     */
    phase: ExecutionPhase;
    /**
     * 
     */
    incident_status: IncidentStatus;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    incident_version: number;
}


/**
 * 
 * @export
 * @interface ExecutionStep
 */
export interface ExecutionStep {
    /**
     * 
     */
    seq_no: number;
    /**
     * 
     */
    status: ExecutionStepStatusEnum;
    /**
     * 
     */
    exit_code?: number | undefined;
    /**
     * 
     */
    redacted_output?: string | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    finished_at?: number | undefined;
}


/**
 * @export
 */
export const ExecutionStepStatusEnum = {
    DispatchIntent: 'DispatchIntent',
    Succeeded: 'Succeeded',
    Failed: 'Failed',
    Skipped: 'Skipped',
    Uncertain: 'Uncertain',
} as const;
export type ExecutionStepStatusEnum = typeof ExecutionStepStatusEnum[keyof typeof ExecutionStepStatusEnum];

/**
 * @type GetActiveMemory200Response
 * 
 * @export
 */
export type GetActiveMemory200Response = BusinessError | GetActiveMemory200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetActiveMemory200ResponseOneOf
 */
export interface GetActiveMemory200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ActiveMemory;
}


/**
 * @type GetExecution200Response
 * 
 * @export
 */
export type GetExecution200Response = BusinessError | GetExecution200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetExecution200ResponseOneOf
 */
export interface GetExecution200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: Execution;
}


/**
 * @type GetExecutionReview200Response
 * 
 * @export
 */
export type GetExecutionReview200Response = BusinessError | GetExecutionReview200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetExecutionReview200ResponseOneOf
 */
export interface GetExecutionReview200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ExecutionReviewHistory;
}


/**
 * @type GetHealthOverview200Response
 * 
 * @export
 */
export type GetHealthOverview200Response = BusinessError | GetHealthOverview200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetHealthOverview200ResponseOneOf
 */
export interface GetHealthOverview200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: Overview;
}


/**
 * @type GetIncident200Response
 * 
 * @export
 */
export type GetIncident200Response = BusinessError | GetIncident200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetIncident200ResponseOneOf
 */
export interface GetIncident200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: IncidentDetail;
}


/**
 * @type GetIncidentTrace200Response
 * 
 * @export
 */
export type GetIncidentTrace200Response = BusinessError | GetIncidentTrace200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetIncidentTrace200ResponseOneOf
 */
export interface GetIncidentTrace200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: GetIncidentTrace200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface GetIncidentTrace200ResponseOneOfData
 */
export interface GetIncidentTrace200ResponseOneOfData {
    /**
     * 
     */
    items: Array<DiagnosticStep>;
}
/**
 * @type GetManifest200Response
 * 
 * @export
 */
export type GetManifest200Response = BusinessError | GetManifest200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetManifest200ResponseOneOf
 */
export interface GetManifest200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestDetail;
}


/**
 * @type GetManifestProbe200Response
 * 
 * @export
 */
export type GetManifestProbe200Response = BusinessError | GetManifestProbe200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetManifestProbe200ResponseOneOf
 */
export interface GetManifestProbe200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestProbeDetail;
}


/**
 * @type GetManifestVersion200Response
 * 
 * @export
 */
export type GetManifestVersion200Response = BusinessError | GetManifestVersion200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetManifestVersion200ResponseOneOf
 */
export interface GetManifestVersion200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestVersionDetail;
}


/**
 * @type GetModelSettings200Response
 * 
 * @export
 */
export type GetModelSettings200Response = BusinessError | GetModelSettings200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetModelSettings200ResponseOneOf
 */
export interface GetModelSettings200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ModelSettingsState;
}


/**
 * @type GetRemediationPlan200Response
 * 
 * @export
 */
export type GetRemediationPlan200Response = BusinessError | GetRemediationPlan200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetRemediationPlan200ResponseOneOf
 */
export interface GetRemediationPlan200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: PlanDetail;
}


/**
 * @type GetTroubleshootingChat200Response
 * 
 * @export
 */
export type GetTroubleshootingChat200Response = BusinessError | GetTroubleshootingChat200ResponseOneOf;
/**
 * 
 * @export
 * @interface GetTroubleshootingChat200ResponseOneOf
 */
export interface GetTroubleshootingChat200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ChatDetail;
}


/**
 * 
 * @export
 * @interface IncidentAction
 */
export interface IncidentAction {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface IncidentDetail
 */
export interface IncidentDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id?: string | undefined;
    /**
     * 
     */
    rule_key?: string | undefined;
    /**
     * 
     */
    status: IncidentStatus;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    opened_at: number;
    /**
     * 最近一次观测到漂移的时间。
     */
    last_seen_at?: number | undefined;
    /**
     * 
     */
    drift_count?: number | undefined;
    /**
     * 漂移事件返回最新探测快照。主动排障尚无快照时省略。
     */
    latest_observation?: Observation | undefined;
    /**
     * 
     */
    matched_memories: Array<IncidentDetailAllOfMatchedMemories>;
    /**
     * 
     */
    root_cause?: string | undefined;
    /**
     * 
     */
    current_plan?: IncidentDetailAllOfCurrentPlan | undefined;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id?: string | undefined;
    /**
     * 
     */
    close_reason?: string | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    resolved_at?: number | undefined;
}


/**
 * 
 * @export
 * @interface IncidentDetailAllOfCurrentPlan
 */
export interface IncidentDetailAllOfCurrentPlan {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    status: PlanStatus;
}


/**
 * 
 * @export
 * @interface IncidentDetailAllOfMatchedMemories
 */
export interface IncidentDetailAllOfMatchedMemories {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 
     */
    root_cause: string;
}

/**
 * 
 * @export
 */
export const IncidentStatus = {
    Open: 'Open',
    Diagnosing: 'Diagnosing',
    PendingApproval: 'PendingApproval',
    Executing: 'Executing',
    Escalated: 'Escalated',
    Resolved: 'Resolved',
} as const;
export type IncidentStatus = typeof IncidentStatus[keyof typeof IncidentStatus];

/**
 * 
 * @export
 * @interface IncidentSummary
 */
export interface IncidentSummary {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id?: string | undefined;
    /**
     * 
     */
    rule_key?: string | undefined;
    /**
     * 
     */
    status: IncidentStatus;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    opened_at: number;
    /**
     * 最近一次观测到漂移的时间。
     */
    last_seen_at?: number | undefined;
    /**
     * 
     */
    drift_count?: number | undefined;
}


/**
 * 
 * @export
 * @interface IncidentVersion
 */
export interface IncidentVersion {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * @type ListActiveMemories200Response
 * 
 * @export
 */
export type ListActiveMemories200Response = BusinessError | ListActiveMemories200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListActiveMemories200ResponseOneOf
 */
export interface ListActiveMemories200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListActiveMemories200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListActiveMemories200ResponseOneOfData
 */
export interface ListActiveMemories200ResponseOneOfData {
    /**
     * 
     */
    items: Array<ActiveMemory>;
}
/**
 * @type ListIncidents200Response
 * 
 * @export
 */
export type ListIncidents200Response = BusinessError | ListIncidents200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListIncidents200ResponseOneOf
 */
export interface ListIncidents200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListIncidents200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListIncidents200ResponseOneOfData
 */
export interface ListIncidents200ResponseOneOfData {
    /**
     * 
     */
    items: Array<IncidentSummary>;
}
/**
 * @type ListManagedNodes200Response
 * 
 * @export
 */
export type ListManagedNodes200Response = BusinessError | ListManagedNodes200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListManagedNodes200ResponseOneOf
 */
export interface ListManagedNodes200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListManagedNodes200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListManagedNodes200ResponseOneOfData
 */
export interface ListManagedNodes200ResponseOneOfData {
    /**
     * 
     */
    items: Array<NodeSummary>;
}
/**
 * @type ListManifestProbes200Response
 * 
 * @export
 */
export type ListManifestProbes200Response = BusinessError | ListManifestProbes200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListManifestProbes200ResponseOneOf
 */
export interface ListManifestProbes200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestProbePage;
}


/**
 * @type ListManifestVersions200Response
 * 
 * @export
 */
export type ListManifestVersions200Response = BusinessError | ListManifestVersions200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListManifestVersions200ResponseOneOf
 */
export interface ListManifestVersions200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestVersionPage;
}


/**
 * @type ListManifests200Response
 * 
 * @export
 */
export type ListManifests200Response = BusinessError | ListManifests200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListManifests200ResponseOneOf
 */
export interface ListManifests200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListManifests200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListManifests200ResponseOneOfData
 */
export interface ListManifests200ResponseOneOfData {
    /**
     * 
     */
    items: Array<ManifestSummary>;
}
/**
 * @type ListMembers200Response
 * 
 * @export
 */
export type ListMembers200Response = BusinessError | ListMembers200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListMembers200ResponseOneOf
 */
export interface ListMembers200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListMembers200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListMembers200ResponseOneOfData
 */
export interface ListMembers200ResponseOneOfData {
    /**
     * 
     */
    items: Array<Member>;
}
/**
 * @type ListMemoryDrafts200Response
 * 
 * @export
 */
export type ListMemoryDrafts200Response = BusinessError | ListMemoryDrafts200ResponseOneOf;
/**
 * 
 * @export
 * @interface ListMemoryDrafts200ResponseOneOf
 */
export interface ListMemoryDrafts200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ListMemoryDrafts200ResponseOneOfData;
}


/**
 * 
 * @export
 * @interface ListMemoryDrafts200ResponseOneOfData
 */
export interface ListMemoryDrafts200ResponseOneOfData {
    /**
     * 
     */
    items: Array<MemoryDraft>;
}
/**
 * 
 * @export
 * @interface ManagedNode
 */
export interface ManagedNode {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    host: string;
    /**
     * 
     */
    port: number;
    /**
     * 
     */
    ssh_user: string;
    /**
     * 
     */
    health_status: NodeHealthStatus;
    /**
     * 是否因 SSH 主机指纹变化而持续阻断此节点。为 true 时前端须显示指纹变化告警，并提示联系管理员核实后重新添加。
     */
    host_key_mismatch: boolean;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    last_probe_at?: number | undefined;
}


/**
 * 使用当前内容版本和修订号。同一操作的重试须复用相同请求标识和参数，返回首次回执。
 * @export
 * @interface ManifestActionRequest
 */
export interface ManifestActionRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
}
/**
 * 
 * @export
 * @interface ManifestDetail
 */
export interface ManifestDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    status: ManifestDetailStatusEnum;
    /**
     * 
     */
    schedule_status: ManifestDetailScheduleStatusEnum;
    /**
     * 调度注册异常时返回脱敏说明。
     */
    schedule_error?: string | undefined;
    /**
     * 
     */
    yaml_content: string;
    /**
     * 
     */
    interval_sec: number;
    /**
     * 
     */
    ops_intent: string;
}


/**
 * @export
 */
export const ManifestDetailStatusEnum = {
    Draft: 'Draft',
    Active: 'Active',
    Suspended: 'Suspended',
    Deleted: 'Deleted',
} as const;
export type ManifestDetailStatusEnum = typeof ManifestDetailStatusEnum[keyof typeof ManifestDetailStatusEnum];

/**
 * @export
 */
export const ManifestDetailScheduleStatusEnum = {
    Pending: 'Pending',
    Ready: 'Ready',
    Failed: 'Failed',
    Stopped: 'Stopped',
} as const;
export type ManifestDetailScheduleStatusEnum = typeof ManifestDetailScheduleStatusEnum[keyof typeof ManifestDetailScheduleStatusEnum];

/**
 * 
 * @export
 * @interface ManifestError
 */
export interface ManifestError {
    /**
     * 400 表示参数、校验或版本与状态冲突等业务错误，403 表示身份验证失败或权限不足，404 表示资源不存在，500 表示服务端错误。
     */
    code: ManifestErrorCodeEnum;
    /**
     * 
     */
    data: ManifestErrorData;
}


/**
 * @export
 */
export const ManifestErrorCodeEnum = {
    NUMBER_400: 400,
    NUMBER_403: 403,
    NUMBER_404: 404,
    NUMBER_500: 500,
} as const;
export type ManifestErrorCodeEnum = typeof ManifestErrorCodeEnum[keyof typeof ManifestErrorCodeEnum];

/**
 * 
 * @export
 * @interface ManifestErrorData
 */
export interface ManifestErrorData {
    /**
     * 可直接展示的脱敏错误提示。
     */
    message: string;
    /**
     * 需要前端区分处理时提供的原因标识，由前后端在实现时约定。
     */
    reason?: string | undefined;
    /**
     * YAML 语法或字段校验失败时提供，鉴权失败与状态冲突时省略。
     */
    issues?: Array<ValidationIssue> | undefined;
}
/**
 * 校验和保存统一接收 YAML 文本。图形表单由前端转换为 YAML。
 * systemd 服务、Docker 容器、端口、证书和资源阈值等规则的字段由详细设计中的基线与探针规范定义，前后端共用该规范。
 * 
 * @export
 * @interface ManifestInput
 */
export interface ManifestInput {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    interval_sec: number;
    /**
     * 
     */
    ops_intent?: string | undefined;
    /**
     * 编辑器输入或前端表单生成的完整 YAML 文本。
     */
    yaml_content: string;
}
/**
 * 
 * @export
 * @interface ManifestProbeDetail
 */
export interface ManifestProbeDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    manifest_version: number;
    /**
     * 
     */
    purpose: ManifestProbeDetailPurposeEnum;
    /**
     * 
     */
    status: ManifestProbeDetailStatusEnum;
    /**
     * 仅成功采集时提供
     */
    is_converged?: boolean | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    started_at: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    finished_at?: number | undefined;
    /**
     * 已记录的规则观测数
     */
    rule_count: number;
    /**
     * 
     */
    drift_count: number;
    /**
     * 对应内容版本的基线名称
     */
    name: string;
    /**
     * 
     */
    observations: Array<RuleObservation>;
    /**
     * 
     */
    error?: string | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    valid_until?: number | undefined;
}


/**
 * @export
 */
export const ManifestProbeDetailPurposeEnum = {
    DryRun: 'DryRun',
    Periodic: 'Periodic',
    PreCheck: 'PreCheck',
    Verify: 'Verify',
    Manual: 'Manual',
} as const;
export type ManifestProbeDetailPurposeEnum = typeof ManifestProbeDetailPurposeEnum[keyof typeof ManifestProbeDetailPurposeEnum];

/**
 * @export
 */
export const ManifestProbeDetailStatusEnum = {
    Succeeded: 'Succeeded',
    Failed: 'Failed',
    Timeout: 'Timeout',
} as const;
export type ManifestProbeDetailStatusEnum = typeof ManifestProbeDetailStatusEnum[keyof typeof ManifestProbeDetailStatusEnum];

/**
 * 
 * @export
 * @interface ManifestProbePage
 */
export interface ManifestProbePage {
    /**
     * 
     */
    items: Array<ManifestProbeSummary>;
    /**
     * 
     */
    has_more: boolean;
    /**
     * 
     */
    next_cursor?: string | undefined;
}
/**
 * 
 * @export
 * @interface ManifestProbeSummary
 */
export interface ManifestProbeSummary {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    manifest_version: number;
    /**
     * 
     */
    purpose: ManifestProbeSummaryPurposeEnum;
    /**
     * 
     */
    status: ManifestProbeSummaryStatusEnum;
    /**
     * 仅成功采集时提供
     */
    is_converged?: boolean | undefined;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    started_at: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    finished_at?: number | undefined;
    /**
     * 已记录的规则观测数
     */
    rule_count: number;
    /**
     * 
     */
    drift_count: number;
}


/**
 * @export
 */
export const ManifestProbeSummaryPurposeEnum = {
    DryRun: 'DryRun',
    Periodic: 'Periodic',
    PreCheck: 'PreCheck',
    Verify: 'Verify',
    Manual: 'Manual',
} as const;
export type ManifestProbeSummaryPurposeEnum = typeof ManifestProbeSummaryPurposeEnum[keyof typeof ManifestProbeSummaryPurposeEnum];

/**
 * @export
 */
export const ManifestProbeSummaryStatusEnum = {
    Succeeded: 'Succeeded',
    Failed: 'Failed',
    Timeout: 'Timeout',
} as const;
export type ManifestProbeSummaryStatusEnum = typeof ManifestProbeSummaryStatusEnum[keyof typeof ManifestProbeSummaryStatusEnum];

/**
 * 
 * @export
 * @interface ManifestSummary
 */
export interface ManifestSummary {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    status: ManifestSummaryStatusEnum;
    /**
     * 
     */
    schedule_status: ManifestSummaryScheduleStatusEnum;
    /**
     * 调度注册异常时返回脱敏说明。
     */
    schedule_error?: string | undefined;
}


/**
 * @export
 */
export const ManifestSummaryStatusEnum = {
    Draft: 'Draft',
    Active: 'Active',
    Suspended: 'Suspended',
    Deleted: 'Deleted',
} as const;
export type ManifestSummaryStatusEnum = typeof ManifestSummaryStatusEnum[keyof typeof ManifestSummaryStatusEnum];

/**
 * @export
 */
export const ManifestSummaryScheduleStatusEnum = {
    Pending: 'Pending',
    Ready: 'Ready',
    Failed: 'Failed',
    Stopped: 'Stopped',
} as const;
export type ManifestSummaryScheduleStatusEnum = typeof ManifestSummaryScheduleStatusEnum[keyof typeof ManifestSummaryScheduleStatusEnum];

/**
 * 
 * @export
 * @interface ManifestVersionDetail
 */
export interface ManifestVersionDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at: number;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    interval_sec: number;
    /**
     * 
     */
    yaml_content: string;
    /**
     * 
     */
    ops_intent: string;
}
/**
 * 
 * @export
 * @interface ManifestVersionPage
 */
export interface ManifestVersionPage {
    /**
     * 
     */
    items: Array<ManifestVersionSummary>;
    /**
     * 
     */
    has_more: boolean;
    /**
     * 
     */
    next_cursor?: string | undefined;
}
/**
 * 
 * @export
 * @interface ManifestVersionRef
 */
export interface ManifestVersionRef {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface ManifestVersionSummary
 */
export interface ManifestVersionSummary {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at: number;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    interval_sec: number;
}
/**
 * 
 * @export
 * @interface Member
 */
export interface Member {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    user_id: string;
    /**
     * 
     */
    username: string;
    /**
     * 
     */
    role: Role;
    /**
     * 
     */
    status: MemberStatusEnum;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    updated_at: number;
}


/**
 * @export
 */
export const MemberStatusEnum = {
    Active: 'Active',
    Disabled: 'Disabled',
} as const;
export type MemberStatusEnum = typeof MemberStatusEnum[keyof typeof MemberStatusEnum];

/**
 * 
 * @export
 * @interface MemberRef
 */
export interface MemberRef {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    user_id: string;
}
/**
 * 
 * @export
 * @interface MemoryConfirmation
 */
export interface MemoryConfirmation {
    /**
     * 
     */
    outcome: MemoryConfirmationOutcomeEnum;
    /**
     * 
     */
    active: ActiveMemory;
}


/**
 * @export
 */
export const MemoryConfirmationOutcomeEnum = {
    Created: 'Created',
    Reused: 'Reused',
    Replaced: 'Replaced',
} as const;
export type MemoryConfirmationOutcomeEnum = typeof MemoryConfirmationOutcomeEnum[keyof typeof MemoryConfirmationOutcomeEnum];

/**
 * 
 * @export
 * @interface MemoryContent
 */
export interface MemoryContent {
    /**
     * 
     */
    symptom_keywords: Array<string>;
    /**
     * 
     */
    root_cause: string;
    /**
     * 
     */
    remediation_steps: Array<string>;
    /**
     * 
     */
    scope_tags: Array<string>;
}
/**
 * 
 * @export
 * @interface MemoryContentFields
 */
export interface MemoryContentFields {
    /**
     * 
     */
    symptom_keywords?: Array<string> | undefined;
    /**
     * 
     */
    root_cause?: string | undefined;
    /**
     * 
     */
    remediation_steps?: Array<string> | undefined;
    /**
     * 
     */
    scope_tags?: Array<string> | undefined;
}
/**
 * 
 * @export
 * @interface MemoryDraft
 */
export interface MemoryDraft {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    symptom_keywords: Array<string>;
    /**
     * 
     */
    root_cause: string;
    /**
     * 
     */
    remediation_steps: Array<string>;
    /**
     * 
     */
    scope_tags: Array<string>;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    source_incident_id: string;
    /**
     * 
     */
    status: MemoryDraftStatusEnum;
    /**
     * 本次诊断参考的历史记忆 ID。没有引用时可省略或返回空数组。
     */
    referenced_memory_ids?: Array<string> | undefined;
    /**
     * 关联修复计划是否经过人工微调，仅供审阅参考，不触发自动替代。
     */
    is_modified: boolean;
    /**
     * 服务端推荐的一条有效记忆及其版本，可为原条目在同一版本链上的 Active 后继。没有推荐目标时省略。
     */
    review_target?: MemoryVersion | undefined;
}


/**
 * @export
 */
export const MemoryDraftStatusEnum = {
    PendingReview: 'PendingReview',
} as const;
export type MemoryDraftStatusEnum = typeof MemoryDraftStatusEnum[keyof typeof MemoryDraftStatusEnum];

/**
 * 
 * @export
 * @interface MemoryStateChange
 */
export interface MemoryStateChange {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    status: MemoryStatus;
}



/**
 * 
 * @export
 */
export const MemoryStatus = {
    PendingReview: 'PendingReview',
    Active: 'Active',
    Superseded: 'Superseded',
    Archived: 'Archived',
    Discarded: 'Discarded',
} as const;
export type MemoryStatus = typeof MemoryStatus[keyof typeof MemoryStatus];

/**
 * 
 * @export
 * @interface MemoryVersion
 */
export interface MemoryVersion {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    memory_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface MessageRequest
 */
export interface MessageRequest {
    /**
     * 用户自然语言问题。
     */
    message: string;
    /**
     * 追问时引用已有的交互会话。
     */
    session_id?: string | undefined;
    /**
     * 由故障页发起时关联已有事件。
     */
    incident_id?: string | undefined;
    /**
     * 针对特定节点提问时提供。
     */
    node_id?: string | undefined;
}
/**
 * 
 * @export
 * @interface MessageText
 */
export interface MessageText {
    /**
     * 用户自然语言问题。
     */
    message: string;
}
/**
 * 
 * @export
 * @interface ModelPolicy
 */
export interface ModelPolicy {
    /**
     * OpenAI 兼容接口地址。
     */
    endpoint_url: string;
    /**
     * 
     */
    diagnosis_model: string;
    /**
     * 
     */
    reviewer_model: string;
    /**
     * 
     */
    max_turns?: number | undefined;
    /**
     * 
     */
    max_concurrent_diag?: number | undefined;
    /**
     * 
     */
    ssh_timeout_sec?: number | undefined;
    /**
     * 
     */
    max_output_bytes?: number | undefined;
    /**
     * 自定义脱敏匹配规则组成的 JSON 数组。
     */
    redaction_rules?: Array<string> | undefined;
}
/**
 * @type ModelSettingsState
 * 
 * @export
 */
export type ModelSettingsState = ConfiguredSettings | UnconfiguredSettings;
/**
 * 
 * @export
 * @interface NodeAddress
 */
export interface NodeAddress {
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    host: string;
    /**
     * 
     */
    port?: number | undefined;
    /**
     * 
     */
    ssh_user: string;
}

/**
 * SSH 主机指纹不匹配时为 Offline。
 * @export
 */
export const NodeHealthStatus = {
    Unknown: 'Unknown',
    Online: 'Online',
    Offline: 'Offline',
} as const;
export type NodeHealthStatus = typeof NodeHealthStatus[keyof typeof NodeHealthStatus];

/**
 * 
 * @export
 * @interface NodeRef
 */
export interface NodeRef {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
}
/**
 * 
 * @export
 * @interface NodeSummary
 */
export interface NodeSummary {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    health_status: NodeHealthStatus;
    /**
     * 为 true 时显示指纹变化告警，提示联系管理员核实后重新添加。
     */
    host_key_mismatch: boolean;
    /**
     * 最近一次探测时间，尚无观测时省略。
     */
    last_probe_at?: number | undefined;
}


/**
 * 
 * @export
 * @interface Observation
 */
export interface Observation {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    probe_id: string;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    observed_at: number;
    /**
     * 
     */
    differences: Array<ProbeDifference>;
}
/**
 * 
 * @export
 * @interface Overview
 */
export interface Overview {
    /**
     * 
     */
    total_nodes: number;
    /**
     * 指纹不匹配的节点按离线处理，不计入健康数。
     */
    healthy_nodes: number;
    /**
     * 首页据此标出因 SSH 主机指纹变化而停用的在管节点，提示联系管理员核实。没有此类节点时返回空数组。
     */
    host_key_mismatch_node_ids: Set<string>;
    /**
     * 最近有效的资源观测；尚无观测的项目不返回。
     */
    resources: Array<OverviewResourcesInner>;
    /**
     * 
     */
    incidents: Array<IncidentSummary>;
}
/**
 * 
 * @export
 * @interface OverviewResourcesInner
 */
export interface OverviewResourcesInner {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    metric: string;
    /**
     * 
     */
    unit: string;
    /**
     * 
     */
    value: number;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    observed_at: number;
}
/**
 * @type PauseManifest200Response
 * 
 * @export
 */
export type PauseManifest200Response = BusinessError | PauseManifest200ResponseOneOf;
/**
 * 
 * @export
 * @interface PauseManifest200ResponseOneOf
 */
export interface PauseManifest200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManifestSummary;
}


/**
 * 
 * @export
 * @interface PlanAction
 */
export interface PlanAction {
    /**
     * 该动作允许微调的参数名及其当前值。空对象或省略表示没有可修改参数。
     */
    editable_parameters?: { [key: string]: string; } | undefined;
    /**
     * 
     */
    seq_no: number;
    /**
     * 
     */
    description: string;
    /**
     * 所审版本中供核对的命令模板，省略凭据明文。
     */
    readonly command: string;
    /**
     * 
     */
    risk_level: PlanActionRiskLevelEnum;
}


/**
 * @export
 */
export const PlanActionRiskLevelEnum = {
    ReadOnly: 'READ_ONLY',
    Mutating: 'MUTATING',
} as const;
export type PlanActionRiskLevelEnum = typeof PlanActionRiskLevelEnum[keyof typeof PlanActionRiskLevelEnum];

/**
 * 
 * @export
 * @interface PlanDetail
 */
export interface PlanDetail {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    status: PlanStatus;
    /**
     * 脱敏根因结论。
     */
    root_cause: string;
    /**
     * 按执行序号升序排列。
     */
    actions: Array<PlanAction>;
    /**
     * 有替代版本时返回该版本的计划 ID。
     */
    replaced_by?: string | undefined;
    /**
     * 已登记执行任务时返回。
     */
    execution_id?: string | undefined;
}


/**
 * 
 * @export
 * @interface PlanRequestId
 */
export interface PlanRequestId {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
}

/**
 * 
 * @export
 */
export const PlanStatus = {
    PlanPending: 'Pending',
    PlanApproved: 'Approved',
    PlanRejected: 'Rejected',
    PlanSuperseded: 'Superseded',
} as const;
export type PlanStatus = typeof PlanStatus[keyof typeof PlanStatus];

/**
 * 
 * @export
 * @interface PlanSuccess
 */
export interface PlanSuccess {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: object;
}


/**
 * 
 * @export
 * @interface PlanVersionRef
 */
export interface PlanVersionRef {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
}
/**
 * 
 * @export
 * @interface ProbeDifference
 */
export interface ProbeDifference {
    /**
     * 
     */
    rule_key: string;
    /**
     * 对应规则的期望值。
     */
    expected: any | null;
    /**
     * 观测到漂移时返回实际值并省略 error。采集失败时省略此字段。
     */
    actual?: any | null | undefined;
    /**
     * 采集失败时返回的脱敏原因，此时省略 actual。
     */
    error?: string | undefined;
}
/**
 * @type RediagnoseIncident200Response
 * 
 * @export
 */
export type RediagnoseIncident200Response = BusinessError | RediagnoseIncident200ResponseOneOf;
/**
 * 
 * @export
 * @interface RediagnoseIncident200ResponseOneOf
 */
export interface RediagnoseIncident200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: IncidentSummary;
}


/**
 * @type RegisterManagedNode200Response
 * 
 * @export
 */
export type RegisterManagedNode200Response = BusinessError | RegisterManagedNode200ResponseOneOf;
/**
 * 
 * @export
 * @interface RegisterManagedNode200ResponseOneOf
 */
export interface RegisterManagedNode200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ManagedNode;
}


/**
 * 
 * @export
 * @interface RegisterNode
 */
export interface RegisterNode {
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    host: string;
    /**
     * 
     */
    port?: number | undefined;
    /**
     * 
     */
    ssh_user: string;
    /**
     * 
     */
    private_key: string;
    /**
     * 
     */
    passphrase?: string | undefined;
}
/**
 * 
 * @export
 * @interface RejectPlanRequest
 */
export interface RejectPlanRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
    /**
     * 重新规划时须遵守的约束。
     */
    constraint: string;
}
/**
 * @type RejectRemediationPlan200Response
 * 
 * @export
 */
export type RejectRemediationPlan200Response = BusinessError | RejectRemediationPlan200ResponseOneOf;
/**
 * 
 * @export
 * @interface RejectRemediationPlan200ResponseOneOf
 */
export interface RejectRemediationPlan200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: RejectionReceipt;
}


/**
 * 
 * @export
 * @interface RejectionReceipt
 */
export interface RejectionReceipt {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 
     */
    status: RejectionReceiptStatusEnum;
}


/**
 * @export
 */
export const RejectionReceiptStatusEnum = {
    Rejected: 'Rejected',
} as const;
export type RejectionReceiptStatusEnum = typeof RejectionReceiptStatusEnum[keyof typeof RejectionReceiptStatusEnum];

/**
 * 
 * @export
 * @interface RemovalReceipt
 */
export interface RemovalReceipt {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    removed_at: number;
}
/**
 * @type RemoveManagedNode200Response
 * 
 * @export
 */
export type RemoveManagedNode200Response = BusinessError | RemoveManagedNode200ResponseOneOf;
/**
 * 
 * @export
 * @interface RemoveManagedNode200ResponseOneOf
 */
export interface RemoveManagedNode200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: RemovalReceipt;
}


/**
 * 
 * @export
 * @interface ResolutionReceipt
 */
export interface ResolutionReceipt {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    status: ResolutionReceiptStatusEnum;
}


/**
 * @export
 */
export const ResolutionReceiptStatusEnum = {
    Resolved: 'Resolved',
} as const;
export type ResolutionReceiptStatusEnum = typeof ResolutionReceiptStatusEnum[keyof typeof ResolutionReceiptStatusEnum];

/**
 * @type ResolveIncident200Response
 * 
 * @export
 */
export type ResolveIncident200Response = BusinessError | ResolveIncident200ResponseOneOf;
/**
 * 
 * @export
 * @interface ResolveIncident200ResponseOneOf
 */
export interface ResolveIncident200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ResolutionReceipt;
}


/**
 * 
 * @export
 * @interface ResolveIncidentRequest
 */
export interface ResolveIncidentRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
    /**
     * 脱敏的人工核查结论及恢复依据。
     */
    evidence: string;
    /**
     * 实际采取的脱敏修复步骤，无修复动作时传空数组。
     */
    repair_steps: Array<string>;
    /**
     * 用于确认恢复的有效快照 ID。有基线但未提供快照时，服务端即时只读复检。
     */
    probe_id?: string | undefined;
}
/**
 * 
 * @export
 * @interface ReviewEvidence
 */
export interface ReviewEvidence {
    /**
     * 提交人是否有证据确认远端命令已结束或从未启动，服务端核对所附依据。
     */
    remote_ended: boolean;
    /**
     * 脱敏核查依据，包括判断远端命令状态的原因和观察结果。
     */
    evidence: string;
    /**
     * 服务端已记录的现场探测快照。缺少有效快照时仍可提交现有证据。
     */
    probe_id?: string | undefined;
    /**
     * 实际采取的脱敏修复步骤。无修复动作时传空数组。
     */
    repair_steps: Array<string>;
}
/**
 * 
 * @export
 * @interface ReviewRecord
 */
export interface ReviewRecord {
    /**
     * 提交人是否有证据确认远端命令已结束或从未启动，服务端核对所附依据。
     */
    remote_ended: boolean;
    /**
     * 脱敏核查依据，包括判断远端命令状态的原因和观察结果。
     */
    evidence: string;
    /**
     * 服务端已记录的现场探测快照。缺少有效快照时仍可提交现有证据。
     */
    probe_id?: string | undefined;
    /**
     * 实际采取的脱敏修复步骤。无修复动作时传空数组。
     */
    repair_steps: Array<string>;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    review_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    reviewer_id: string;
    /**
     * 自 1970-01-01T00:00:00Z 起的毫秒数。
     */
    created_at: number;
}
/**
 * 
 * @export
 * @interface ReviewTarget
 */
export interface ReviewTarget {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
}
/**
 * 
 * @export
 * @interface RevisePlanParametersRequest
 */
export interface RevisePlanParametersRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    plan_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version: number;
    /**
     * 
     */
    changes: Array<RevisePlanParametersRequestAllOfChangesInner>;
}
/**
 * 
 * @export
 * @interface RevisePlanParametersRequestAllOfChangesInner
 */
export interface RevisePlanParametersRequestAllOfChangesInner {
    /**
     * 
     */
    seq_no: number;
    /**
     * 对应动作返回的可修改参数名。
     */
    parameter: string;
    /**
     * 
     */
    value: string;
}

/**
 * 
 * @export
 */
export const Role = {
    Admin: 'Admin',
    Operator: 'Operator',
    Viewer: 'Viewer',
} as const;
export type Role = typeof Role[keyof typeof Role];

/**
 * 
 * @export
 * @interface RuleObservation
 */
export interface RuleObservation {
    /**
     * 
     */
    rule_key: string;
    /**
     * 基线期望值，保留规则定义的 JSON 类型。
     */
    expected: any | null;
    /**
     * 探针有效采集的实际值，保留规则定义的 JSON 类型。
     */
    actual: any | null;
    /**
     * 
     */
    drifted: boolean;
}
/**
 * 
 * @export
 * @interface SaveDraftRequest
 */
export interface SaveDraftRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    interval_sec: number;
    /**
     * 
     */
    ops_intent?: string | undefined;
    /**
     * 编辑器输入或前端表单生成的完整 YAML 文本。
     */
    yaml_content: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    manifest_id?: string | undefined;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version?: number | undefined;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    revision?: number | undefined;
}
/**
 * @type SaveManifestDraft200Response
 * 
 * @export
 */
export type SaveManifestDraft200Response = GetManifest200ResponseOneOf | ManifestError;
/**
 * 
 * @export
 * @interface SaveModelSettings
 */
export interface SaveModelSettings {
    /**
     * OpenAI 兼容接口地址。
     */
    endpoint_url: string;
    /**
     * 
     */
    diagnosis_model: string;
    /**
     * 
     */
    reviewer_model: string;
    /**
     * 
     */
    max_turns?: number | undefined;
    /**
     * 
     */
    max_concurrent_diag?: number | undefined;
    /**
     * 
     */
    ssh_timeout_sec?: number | undefined;
    /**
     * 
     */
    max_output_bytes?: number | undefined;
    /**
     * 自定义脱敏匹配规则组成的 JSON 数组。
     */
    redaction_rules?: Array<string> | undefined;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    version?: number | undefined;
    /**
     * 
     */
    api_key?: string | undefined;
}
/**
 * @type SaveModelSettings200Response
 * 
 * @export
 */
export type SaveModelSettings200Response = BusinessError | SaveModelSettings200ResponseOneOf;
/**
 * 
 * @export
 * @interface SaveModelSettings200ResponseOneOf
 */
export interface SaveModelSettings200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ConfiguredSettings;
}


/**
 * @type SendTroubleshootingMessage200Response
 * 
 * @export
 */
export type SendTroubleshootingMessage200Response = BusinessError | SendTroubleshootingMessage200ResponseOneOf;
/**
 * 
 * @export
 * @interface SendTroubleshootingMessage200ResponseOneOf
 */
export interface SendTroubleshootingMessage200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ChatAccepted;
}


/**
 * @type SessionResult
 * 
 * @export
 */
export type SessionResult = BusinessError | SessionSuccess;
/**
 * 
 * @export
 * @interface SessionSuccess
 */
export interface SessionSuccess {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: SessionUser;
}


/**
 * 
 * @export
 * @interface SessionUser
 */
export interface SessionUser {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    user_id: string;
    /**
     * 
     */
    username: string;
    /**
     * 
     */
    role: SessionUserRoleEnum;
}


/**
 * @export
 */
export const SessionUserRoleEnum = {
    Viewer: 'Viewer',
    Operator: 'Operator',
    Admin: 'Admin',
} as const;
export type SessionUserRoleEnum = typeof SessionUserRoleEnum[keyof typeof SessionUserRoleEnum];

/**
 * 
 * @export
 * @interface SetMemberRole
 */
export interface SetMemberRole {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    user_id: string;
    /**
     * 
     */
    role: Role;
}


/**
 * 
 * @export
 * @interface SubmitExecutionReview
 */
export interface SubmitExecutionReview {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    execution_id: string;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    incident_id: string;
    /**
     * 提交人是否有证据确认远端命令已结束或从未启动，服务端核对所附依据。
     */
    remote_ended: boolean;
    /**
     * 脱敏核查依据，包括判断远端命令状态的原因和观察结果。
     */
    evidence: string;
    /**
     * 服务端已记录的现场探测快照。缺少有效快照时仍可提交现有证据。
     */
    probe_id?: string | undefined;
    /**
     * 实际采取的脱敏修复步骤。无修复动作时传空数组。
     */
    repair_steps: Array<string>;
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    request_id: string;
    /**
     * 资源版本。提交针对特定版本的操作时使用已读取的版本值。
     */
    incident_version: number;
}
/**
 * @type SubmitExecutionReview200Response
 * 
 * @export
 */
export type SubmitExecutionReview200Response = BusinessError | SubmitExecutionReview200ResponseOneOf;
/**
 * 
 * @export
 * @interface SubmitExecutionReview200ResponseOneOf
 */
export interface SubmitExecutionReview200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ExecutionReviewReceipt;
}



/**
 * 
 * @export
 */
export const SuccessCode = {
    Success: 200,
} as const;
export type SuccessCode = typeof SuccessCode[keyof typeof SuccessCode];

/**
 * @type TestManagedNode200Response
 * 
 * @export
 */
export type TestManagedNode200Response = BusinessError | TestManagedNode200ResponseOneOf;
/**
 * 
 * @export
 * @interface TestManagedNode200ResponseOneOf
 */
export interface TestManagedNode200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ConnectionResult;
}


/**
 * 
 * @export
 * @interface UnconfiguredSettings
 */
export interface UnconfiguredSettings {
    /**
     * 
     */
    configured: boolean;
}
/**
 * @type ValidateManifest200Response
 * 
 * @export
 */
export type ValidateManifest200Response = ManifestError | ValidateManifest200ResponseOneOf;
/**
 * 
 * @export
 * @interface ValidateManifest200ResponseOneOf
 */
export interface ValidateManifest200ResponseOneOf {
    /**
     * 
     */
    code: SuccessCode;
    /**
     * 
     */
    data: ValidateManifestResult;
}


/**
 * 
 * @export
 * @interface ValidateManifestRequest
 */
export interface ValidateManifestRequest {
    /**
     * API 资源或幂等请求的 UUID 标识。
     */
    node_id: string;
    /**
     * 
     */
    name: string;
    /**
     * 
     */
    interval_sec: number;
    /**
     * 
     */
    ops_intent?: string | undefined;
    /**
     * 编辑器输入或前端表单生成的完整 YAML 文本。
     */
    yaml_content: string;
}
/**
 * 
 * @export
 * @interface ValidateManifestResult
 */
export interface ValidateManifestResult {
    /**
     * 校验通过的 YAML 原文。
     */
    yaml_content: string;
}
/**
 * 每条校验错误至少提供行号或字段路径之一。
 * @export
 * @interface ValidationIssue
 */
export interface ValidationIssue {
    /**
     * 可定位到 YAML 文本时提供从 1 开始的行号。
     */
    line?: number | undefined;
    /**
     * 可定位到规则或表单字段时提供字段路径。
     */
    field?: string | undefined;
    /**
     * 具体错误说明。
     */
    message: string;
}
