// The props the handlers send, by the same names.

export interface Project {
    id: string
    name: string
    path: string
}

export interface Autopilot {
    position: 'off' | 'stops' | 'free'
    suspended: string
}

export interface RunEntry {
    id: string
    task: string
    class: string
    mode: string
    status: string
    need: string
    reason: string
    evaluation: string
    acceptance: string
    createdAt: string
    strip: string[]
}

export interface NodeBrief {
    id: string
    status: string
    from: string
    wrote: string
    attempts: RouteAttempt[]
    waits: Span[]
    sums: Sum[]
    maxAttempts: number
}

export interface Span {
    from: string
    to: string
    open: boolean
    outcome: string
}

export interface RouteAttempt {
    id: string
    number: number
    status: string
    kind: string
    sums: Sum[]
    span: Span | null
}

export interface Stage {
    name: string
    reads: string[]
    writes: string
    executor: Executor
    nodes: NodeBrief[]
}

export interface Sum {
    metric: string
    unit: string
    value: number | null
    attempts: number
    missing: number
    running: number
    estimated: boolean
}

export interface Times {
    workMs: number
    waitingMs: number
    running: boolean
    unknown: number
}

export interface Run extends RunEntry {
    baseCommit: string
    /** When the run's figures were read, by the server's clock. */
    readAt: string
    stages: Stage[]
    sums: Sum[]
    times: Times
}

export interface Artifact {
    id: string
    kind: string
    digest: string
    size: number
    text: string
    error: string
    truncated: boolean
    binary: boolean
    gone: boolean
}

export interface Executor {
    runtime: string
    provider: string
    model: string
}

export interface Attempt {
    id: string
    number: number
    status: string
    requested: Executor
    model: string
    runtimeVersion: string
    failure: { kind: string; message: string } | null
}

export interface Node {
    id: string
    stage: string
    status: string
    from: string
    inputs: Artifact[]
    output: Artifact | null
    executor: Executor
    instructionVersion: string
    maxAttempts: number
    attempts: Attempt[]
    sums: Sum[]
}

export interface JournalEvent {
    seq: number
    type: string
    actor: string
    reason: string
    at: string
    node: string
    attempt: string
}

export interface JournalPart {
    run: string
    events: JournalEvent[]
    cursor: number
    before: number
    older: boolean
    replaced: boolean
}

export interface Decision {
    seq: number
    run: string
    task: string
    kind: string
    question: string
    options: string[]
    choice: string
    reason: string
    at: string
}

export interface Frame {
    projects: Project[]
    project: Project
    autopilot: Autopilot
    runs: RunEntry[]
    decided: Decision[]
    decidedCount: number
    /** When the server read this, by its clock. */
    now: string
}

export interface Waiting {
    need: string
    reason: string
    stage: string
    questions: { id: string; text: string; options: string[]; recommended: string; reason: string }[]
    error: string
}
