// The props the handlers send, by the same names.

import type { Card } from './board'
import type { Channel } from './channel'
import type { MergeScripts } from './scripts'

/** The accounts known here for the forge of a project, with its name and its command to sign in. */
export interface Accounts {
    logins: string[]
    service: string
    signIn: string
    error: string
}

/** A person's answer whether they trust a project; "" while it waits for one. */
export type Trust = '' | 'yes' | 'no'

export interface Project {
    id: string
    name: string
    path: string
    trust?: Trust
}

export interface Autopilot {
    position: 'off' | 'stops' | 'free'
    suspended: string
    /** When Reel tries by itself: after a suspension, or the wait for the provider that waits names. */
    again?: string | null
    waits?: '' | 'provider_limit' | 'network'
    /** How far the autopilot takes the work of its runs. */
    reach: Level
}

/** A pull request Reel stopped leading: the reason in the words of the journal and what the person can do. */
export interface PullLeft {
    reason: string
    url: string
    /** What the person can do about it, as the lists say it, and here the same on the page of the run. */
    do: string
    here: string
    /** The person is waited for: it was not their own word, and no later run of the task goes on. */
    waits: boolean
    /** "Check again" would be taken; end is the end of the wait it names. */
    again: boolean
    /** Reel looks at it again by itself, as do tells. */
    looks: boolean
    end: number
}

export interface RunEntry {
    id: string
    task: string
    class: string
    mode: string
    /** A small fix: a manual run in a tree of Reel's own, not in the checkout. */
    fix?: boolean
    /** It works in the project's folder, and holds it while it is not finished. The mode does not say so. */
    inCheckout?: boolean
    status: string
    need: string
    reason: string
    evaluation: string
    acceptance: string
    createdAt: string
    strip: string[]
    /** A person is asked whether to merge what the finished run sent. */
    asksMerge: boolean
    /** A script of the run's merge wants the person: "failed", "unknown" or "waits". */
    script?: '' | 'failed' | 'unknown' | 'waits'
    /** A question about the card of its issue waits for the person. */
    cardAsks?: boolean
    /** A message to the team about its pull request waits for the person. */
    messageAsks?: boolean
    /** The server's word that nothing of the run goes on or waits for anybody. */
    finished?: boolean
    /** An agent proposes something about it that waits for a press. */
    proposed?: boolean
    /** Its pull request, where Reel stopped leading it. */
    pullLeft?: PullLeft | null
}

/** One of the runs of a task, as the page of any of them lists them. */
export interface TaskRun {
    id: string
    status: string
    need: string
    asksMerge: boolean
    reason: string
    createdAt: string
    pullLeft?: PullLeft | null
}

export interface NodeBrief {
    id: string
    status: string
    from: string
    wrote: string
    /** What came to the run with this node and no stage of it wrote. */
    given?: { id: string; kind: string }[]
    attempts: RouteAttempt[]
    waits: Span[]
    sums: Sum[]
    maxAttempts: number
    /** No agent worked here: the change was taken as it was from the run before. */
    carried?: boolean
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
    /** The run before made what the stage makes, so this run does not. */
    before?: boolean
    name: string
    reads: string[]
    writes: string
    executor: Executor
    nodes: NodeBrief[]
}

/** A stage of the route that people carry out outside Reel, once the run sent its pull request. */
export interface Outside {
    name: string
    /** What ends its wait: "person" is the person's word on this page, "approved" also the approval of the pull request. */
    signal: string
    /** Names the wait for the press that ends it, 0 before it began. */
    wait: number
    /** null before it began. */
    span: Span | null
    /** Why the approval is not read any more; only the person's word ends the wait then. */
    stuck?: '' | 'over' | 'unread'
}

/** The review of the pull request on the forge, as it was last read. */
export interface Review {
    read: boolean
    /** It was read for the last time. */
    over: boolean
    /** Why what was read cannot be shown. */
    error: string
    /** Why it is not read since unreadAt, "" when it is. */
    unread: string
    unreadAt: string | null
    /** The rounds of the people together. */
    rounds: number
    reviewers: Reviewer[]
}

export interface Reviewer {
    /** "" for one the forge does not name. */
    name: string
    kind: 'person' | 'bot' | 'team'
    /** Whose turn it is, "" when that is not known. */
    state: 'new' | 'follow_up' | 'author' | 'done' | ''
    rounds: ReviewRound[]
}

export interface ReviewRound {
    verdict: string
    /** False for a round that is only waited for. */
    reviewed: boolean
    /** null where nobody waited. */
    review: ReviewWait | null
    fixes: ReviewWait | null
}

export interface ReviewWait {
    from: string | null
    /** null while it goes on. */
    to: string | null
    /** Why neither is known. */
    why: '' | 'not_asked' | 'untold' | 'overlapped'
}

/** What goes on with people outside Reel: the page of a project's reviews and board. */
export interface Reviews {
    /** Git is held off the project, so nothing of this is read. */
    held: boolean
    requests: {
        /** The forge was read at least once as the account in use. */
        read: boolean
        /** The sources that are not read, and whether each was before. */
        silent: { source: 'forge' | 'channel'; why: string; since: string; read: boolean }[]
        /** Each group in its order. */
        items: ReviewRequest[]
        /** All that are over, those that are left out too. */
        done: number
    }
    pulls: OpenPull[]
    board: {
        allowed: boolean
        /** Why the cards cannot be shown. */
        error: string
        columns: string[]
        cards: BoardCard[]
        /** The cards nothing leads further, which are left out. */
        over: number
        /** The section that was sent last, while it may still come to the default branch. */
        sent?: { url: string; number: number } | null
    }
}

/** A pull request of somebody else that the person was asked by name to review. */
export interface ReviewRequest {
    url: string
    number: number
    title: string
    author: string
    /** Whose turn it is, "" when that is not known: unread says why. */
    state: Reviewer['state']
    unread: string
    /** Since when it is that turn, null when it is not known or is over. */
    since: string | null
    /** The team's channel made it a request. */
    named: boolean
}

export interface OpenPull {
    url: string
    run: string
    task: string
    /** The stages outside that go on. */
    waits: Outside[]
    review: Review
}

export interface BoardCard extends Card {
    run: string
    task: string
    /** Nothing leads it since the board was allowed, so it is not read. */
    idle: boolean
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

export interface Finding {
    id: string
    severity: string
    status: string
    /** The file with its line, "-" when there is none. */
    where: string
    summary: string
    reason: string
    round: number
    /** The work is not sent while it stands so. */
    blocks: boolean
}

export interface Times {
    workMs: number
    waitingMs: number
    running: boolean
    unknown: number
}

/** A person's word on a run, an agent's or Reel's own: who, when and why, "" when no reason was named. */
export interface Said {
    by: 'you' | 'agent' | 'reel'
    /** The program of an agent's conversation. */
    client?: string
    at: string
    why: string
}

/** One time somebody decided about a run: a person, an agent, the autopilot or Reel. */
export interface Intervention {
    at: string
    by: string
    client?: string
    stage: string
    /** The kind of the decision, or the type of the event where there was none. */
    kind: string
    question: string
    choice: string
    /** "" when no reason was named. */
    reason: string
    /** Why a run was sent back, absent for anything else and where no cause was named. */
    cause?: string
    /** The digest or commit a yes was for, "" for the rest. */
    for: string
}

/** What a branch is to the commit of a run, in one place; "unknown" is never "none". */
export type Held = 'unknown' | 'none' | 'ours' | 'other' | 'there' | 'no_forge' | 'unasked'

export interface Sent {
    branch: string
    local: Held
    remote: Held
    pull: 'unknown' | 'none' | 'open' | 'merged' | 'closed' | 'unattributed' | 'no_forge' | 'unasked'
    number: number
    url: string
}

/** What can be told now of an attempt nobody knows the end of. */
export interface Outcome {
    /** Why nothing can be said; "" otherwise. */
    error: string
    /** Both are "" for the stage that sends, and sent is null for every other. */
    process: '' | 'ended' | 'may_run' | 'unknown'
    files: '' | 'same' | 'different' | 'busy' | 'unknown'
    sent: Sent | null
}

/** What changed around a paused run; "unknown" is never "nothing". */
export interface Changes {
    /** Why nothing can be said; "" otherwise. */
    error: string
    /** The pause it was asked of. */
    stop: number
    /** commits is null where main was not compared; asOf is when the copy of it was fetched, "" where nobody wrote that down. */
    main: { state: 'known' | 'silent' | 'unasked' | 'level' | 'no_origin' | 'fetching' | 'unknown'; commits: number | null; asOf: string }
    /** "none": the run has changed no file, so there is nothing to hold against main. */
    same: { state: 'none' | 'known' | 'unknown'; names: string[] }
    knowledge: { state: 'known' | 'unknown'; names: string[] }
    /** With "different" and no names there were too many to keep; "unkept": nobody noted them when the pause began. */
    files: { state: 'same' | 'different' | 'unknown' | 'unkept'; names: string[] }
}

export interface Run extends RunEntry {
    /** The yes to sending was to the merge too. */
    oneYes?: boolean
    /** Of its pull request; null when it opened none. */
    review?: Review | null
    /** That of its issue on the team's board; null when there is none to follow. */
    card?: Card | null
    /** What was said to the team in its channel about its pull request; null while nothing was asked. */
    channel?: Channel | null
    /** What a person said it broke after its merge; null while it is not merged. */
    defects?: Defects | null
    /** Every run of the task, this one among them, the newest first. */
    runs?: TaskRun[]
    /** Every decision about the run and those it replaced, the oldest first. */
    history?: Intervention[]
    /** The project's scripts of the run's merge; null when there are none. */
    scripts?: MergeScripts | null
    /** The first class of a task that had none, and who chose it; null for any other. */
    judged: { class: string; reason: string; by: 'agent' | 'person' | 'file' } | null
    /** From the specification, or from the brief while there is none. */
    criteria: { items: string[]; source: '' | 'specification' | 'design' | 'brief'; error: string }
    /** The run that replaced this one, and the run with no class this one followed; "" when none. */
    next: string
    previous: string
    /** The run whose work this one continues on a newer commit, "" when none. */
    continues?: string
    /** The run whose pull request this one resolves a conflict of, and the newest run that was started to
     *  resolve a conflict of this one's; "" when none. */
    resolves?: string
    resolved_by?: string
    /** "" for the full route. */
    depth?: string
    /** The highest class of the runs before, when the work came down from it. */
    lowered?: { from: string; reason: string } | null
    baseCommit: string
    /** When the run's figures were read, by the server's clock. */
    readAt: string
    stages: Stage[]
    outside?: Outside[]
    /** What review found, what blocks first. */
    findings?: Finding[]
    sums: Sum[]
    times: Times
    cancelling: boolean
    /** The pause that stands; null when none was asked. Asked and not honoured, the run goes on. */
    pause?: (Said & { honoured: boolean; since?: string | null }) | null
    /** The attempt that can be stopped, and whether a stop of it is asked; null when none works. */
    stoppable?: { attempt: string; node: string; asked: boolean } | null
    /** Who stopped the stage the run waits at, and why; null at any other stop. */
    stopped?: Said | null
    /** A person asked not to merge and the forge has not been asked yet how the pull request stands. */
    held?: boolean
    /** What a manual run left in the main checkout, and why; "" when nothing. */
    left: string
    /** How far the run was started to go. */
    reach: Level
    /** What the wait for a merge counts from: the end of the ship stage, or the person's yes or "Check again". */
    mergeSince: string | null
    /** The person said yes to the merge. */
    allowed: boolean
    /** Who said yes to the design; null while nobody did. */
    approved?: { by: 'person' | 'reel'; at: string } | null
    /** What is known of the checks Reel ran itself; null when it ran them all, or nothing is sent. */
    own?: OwnChecks | null
    /** What did not run here of a run without stops that was merged, or is about to be. */
    unchecked?: string[] | null
    /** What the person is asked about merging; null while they are not. */
    asked: { commit: string; number: number; url: string; version: Version; updated: boolean; conflict?: boolean; kept?: string[] | null; left?: string[] | null; macOnly?: string[] | null; proven?: { what: string; check: string }[] | null; unproven?: { what: string; left: string }[] | null } | null
    /** How the wait for a merge ended; null while it has not. left names an end that left it open,
     *  next that the run that resolved its conflict leads it since. */
    merge: { merged: boolean; reason: string; left: number; next?: boolean; task?: '' | 'waits' | 'open'; why?: string } | null
}

/** The checks of the project that Reel itself ran; without are the profiles it does not run. */
export interface OwnChecks {
    known: boolean
    ran: boolean
    without: string[] | null
}

/** How far Reel takes the work of a run by itself. */
export type Level = 'ask' | 'commit' | 'branch' | 'pull_request' | 'merge'

/** What would be sent of one file. */
export interface FileChange {
    path: string
    added: number
    removed: number
    /** The changed lines as git prints them, from the first "@@" on; where there are none, unshown says why. */
    lines: string
    unshown: string
    /** Whether the person may leave it out. */
    leavable: boolean
    /** A document that was bound to other files, and not for this change. */
    unrelated: boolean
}

/** What a run that waits to be seen would send, word for word. */
export interface Preview {
    error: string
    repository: string
    account: string
    branch: string
    base: string
    /** Empty, as is the body, when no pull request would be opened. */
    title: string
    body: string
    changes: FileChange[]
    leftOut: string[]
    /** Names all of this; the yes sends it back. */
    digest: string
    /** How far a yes would take the run now. */
    to: Level
    /** Whether a yes to this is to the merge too, once the checks pass. */
    merges?: boolean
    /** Whether Reel would have a conflict of the request resolved by a run. */
    resolves?: boolean
    /** Whether this run is such a one: its commit goes into the request that is open already. */
    resolving?: boolean
    /** What a person edits of the title and the body. */
    words?: { title: string; text: string }
    /** Names Reel's own text, which an edit is written over. */
    own?: string
    /** Whether what is shown is a person's text. */
    reworded?: boolean
    /** Whether it is a release, which is changed through its notes and never sent back. */
    release?: boolean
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
    pull: Pull | null
}

export interface Pull {
    url: string
    number: number
    branch: string
    commit: string
    /** The branch is in the project's own repository and nothing was sent. */
    local: boolean
    leftOut: string[]
    version: Version
}

/** What a sent commit does to the version the project declares: file, old and new are set for a raise. */
export interface Version {
    /** False when Reel cannot tell whether the version is raised. */
    known: boolean
    file: string
    old: string
    new: string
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
    /** The change kept of an attempt before its files were put back; digest "" where nothing differed. */
    unfinished: Artifact | null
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
    /** The conversations about the node; absent where none can be had. */
    discuss?: Discuss
}

/** What a node's "Discuss" can do. */
export interface Discuss {
    /** Why no terminal can be opened, "" when it can. */
    no: string
    /** Why the stage cannot be run again, as a sentence, so it is only asked about; "" when it can. */
    ask: string
    /** The attempt at work is stopped before the stage runs again. */
    stops: boolean
    /** The stages that run again after it. */
    then: string[]
    /** A kept conversation goes on. */
    continues: boolean
    /** The known cost in USD of the talks about this node; null when none is known. */
    cost: number | null
    talks: number
}

/** The last conversation about the run and the agreement that waits. */
export interface Talk {
    name: string
    node: string
    stage: string
    /** Somebody talks now, in this or another window. */
    live: boolean
    started: string
    ended: string
    /** "" only while live. */
    how: '' | 'ended' | 'agreement' | 'broken off' | 'not started'
    /** The run waits on it. */
    holds: boolean
    /** The stage that does not begin meanwhile, "" for none. */
    before: string
    note: string
    draft: Agreed | null
}

/** An agreement the agent wrote, which waits for the person. */
export interface Agreed {
    digest: string
    text: string
    node: string
    stage: string
    /** The accepted criteria confirming it may take back; named are ticked beforehand. */
    accepted: { what: string; words: string; named: boolean }[]
}

export interface JournalEvent {
    seq: number
    type: string
    actor: string
    reason: string
    at: string
    node: string
    attempt: string
    /** What a published verification says of the work and of the checks Reel ran; left out where it cannot be read. */
    result?: 'passed' | 'failed' | 'unproven'
    checks?: string
    /** The checks of the pull request that a published verification waits for, where nothing else is open in it. */
    waits?: string[]
    /** What a published verification calls failed, and whether there may be more. */
    failed?: string[]
    more?: boolean
}

export interface JournalPart {
    run: string
    events: JournalEvent[]
    cursor: number
    before: number
    older: boolean
    replaced: boolean
    /** The folder of the run's tree, and how often Reel repairs by itself. */
    root?: string
    repairs?: number
}

export interface Startable {
    id: string
    title: string
    class: string
    /** Why the task cannot be started, or "". */
    why: string
    /** What a task that can be started lacks, or "". */
    warning?: string
}

export interface TaskList {
    tasks: Startable[]
    dir: string
    account: string
    reach: Level
    error: string
}

/** A message to the person that did not certainly go out. */
export interface Notice {
    state: 'failed' | 'unknown'
    reason: string
    /** The project and the task. */
    where: string
    at: string
}

export interface Frame {
    projects: Project[]
    project: Project
    autopilot: Autopilot
    runs: RunEntry[]
    /** How many runs of the project wait for the person. */
    waitingCount?: { runs: number; queue: number; specs: number }
    /** Stands over every page while the newest Telegram message did not certainly go out. */
    notice?: Notice | null
    /** When the server read this, by its clock. */
    now: string
    /** Absent only where the server has no forge. */
    forge?: Forge
}

/** Something the agent of a conversation acted on. */
export interface ConversationLink {
    kind: 'task' | 'run' | 'proposal'
    task: string
    run: string
    /** The page a proposal stands on, "" for the other kinds. */
    place?: '' | 'runs' | 'queue' | 'specs'
}

/** One conversation about a project. */
export interface ConversationRow {
    name: string
    previous: string
    continuedIn: string
    live: boolean
    startedAt: string
    endedAt: string | null
    /** "closed", "cut off", "not cleaned up" or "not started", "" while it is open. */
    end: string
    continue: boolean
    /** Why it cannot be gone on with. */
    why: string
    /** The CLI's estimate, null where it said none. */
    cost: number | null
    links: ConversationLink[]
    /** How a live one stands, null for an ended one. */
    alive?: Alive | null
}

export interface Alive {
    /** A page has it. */
    attached: boolean
    /** When it ends for want of a page, null while one has it, and by its hours. */
    aloneEndsAt: string | null
    endsAt: string
    /** The CLI's estimate of what it cost so far, null where it said none. */
    spent: number | null
    /** The agent waits for the person's word. */
    waits?: boolean
    /** The beginning of what the person first said, "" while they said nothing. */
    topic?: string
}

/** What the conversations of the last 30 days cost, apart from the runs. */
export interface Spent {
    usd: number
    counted: number
    missing: number
}

/** One project as the page of all of them shows it. */
export interface Overview extends Project {
    suspended: string
    /** Why its runs cannot be shown, "" when they can. */
    error: string
    /** What goes on in it, without what waits for the person. */
    going: RunEntry[]
    waiting: number
    /** Why its queue cannot be shown, "" when it can. */
    unread: string
    queue: Pick<QueueItem, 'id' | 'started' | 'finished' | 'run'>[]
}

/** What the project's forge calls itself and a pull request, and the program that signs in. */
export interface Forge {
    service: string
    request: string
    /** "" where none was read. */
    tool: string
}

export interface Question {
    id: string
    text: string
    options: string[]
    recommended: string
    reason: string
}

export interface Waiting {
    need: string
    /** The cancel that is asked and waits behind an unknown outcome; null when there is none. */
    cancel?: Said | null
    reason: string
    stage: string
    /** The outcome is unknown and the old process may still run. */
    stillRuns?: boolean
    /** The stop the page shows: an action names it, and is refused once the run has moved on. */
    node: string
    stop: number
    /** The class a stage asked for, and whether there is a route to start along it. */
    raised: string
    higher: boolean
    /** It is below the run's class, and why the stage asked. */
    lower?: boolean
    why?: string
    /** The classes a run with no class can be started as. */
    classes?: string[]
    /** The run records findings and reads a repair again. */
    reReview?: boolean
    questions: Question[]
    error: string
    /** The design that waits, null at any other stop and when it cannot be read. */
    gate?: Gate | null
    /** The project's scripts whose refusal waits and may be set aside. */
    hooks?: { gate: string; path: string }[]
    /** What a verification could not prove here, and what a person can do about it, in Reel's words. */
    /** `accepted` and `words` say that a person accepted one on the page. */
    unproven?: { what: string; why: string; accepted?: boolean; words?: string }[]
    advice?: string
    /** The advice is about the ports of this Mac, which the project's settings open. */
    ports?: boolean
    /** The level was lowered below the pull request whose check a criterion waits for. */
    lowered?: boolean
    /** Whether the run may be continued on a newer commit, and why that comes before a repair: every red check is red without the change too, or its author found nothing to repair. */
    fresh?: '' | 'offered' | 'old' | 'author'
    /** The task the run was said to wait for, null where nobody said. */
    breakage?: Breakage | null
}

/** The task that mends what holds a run: its newest run, "" while it has none, and how that stands. */
export interface Breakage {
    task: string
    run: string
    merged: boolean
    /** Its newest run is not finished. */
    open: boolean
    /** It was named at an earlier verification: what is red now may be something else. */
    earlier: boolean
}

/** What the form of a new task is filled with to mend what holds a run. */
export interface BreakageDraft {
    run: string
    /** The stop it waits at: what is filled in is of that one. */
    node: string
    stop: number
    /** The task the run waits for now, "" for none, and whether it is merged: the press is held to both. */
    mending: string
    merged: boolean
    title: string
    goal: string
    /** One no task has yet, "" where none was found. */
    id: string
    depth: string
    priority: number
}

/** The task filed to mend a defect: its newest run, "" while it has none, and how that stands. */
export interface DefectTask {
    task: string
    run: string
    /** Its newest run is not finished. */
    open: boolean
    merged: boolean
}

/** One mark of a run: what a person said it broke, in their words. */
export interface Defect {
    mark: number
    text: string
    by: string
    at: string
    takenBackAt?: string
    task: DefectTask | null
}

/** Whether a person marked a merged run. "not marked" is no word that it broke nothing. */
export interface Defects {
    state: 'marked' | 'not marked'
    /** Those that stand. */
    marks: Defect[]
    takenBack: Defect[]
}

/** What the form of a new task is filled with to mend what a merged run broke. */
export interface DefectDraft {
    run: string
    mark: number
    title: string
    goal: string
    /** One no task has yet, "" where none was found. */
    id: string
    /** The task the mark has now, "" for none, which the press is held to. */
    mending: string
}

/** What stands at a gate: the texts a yes is given to, whole, and the one digest of them all. */
export interface Gate {
    digest: string
    /** The design alone, or the specification, the alternatives and the design. */
    documents: GateDocument[]
    questions: { text: string; context: string; options: string[]; recommended: string }[]
}

export type DocumentKind = 'specification' | 'alternatives' | 'design'

export interface GateDocument {
    kind: DocumentKind
    /** The node that wrote it. */
    node: string
    text: string
    /** Against the text of the last answer, null before one. */
    changes: { changed: { title: string; text: string }[]; same: string[]; gone: string[] } | null
}

/** outside marks a stage that people carry out outside Reel. */
type RouteStages = { name: string; writes: string; executor: Executor; outside?: boolean }[]

export interface ClassRoute {
    class: string
    /** Why no run can start along it, or "". */
    why?: string
    /** The full route; lean and hotfix are what those depths leave of it. */
    stages: RouteStages
    lean?: RouteStages
    hotfix?: RouteStages
}

/** The route of each class at the checkout's commit, or why they cannot be read. */
export interface Routes {
    /** What "My setting" is now for the project. */
    depth?: string
    error: string
    classes: ClassRoute[]
}

/** A task that went to the queue, as the queue has it. */
export interface Queued {
    id: string
    class: string
    /** Why the autopilot leaves it, or "". */
    why: string
    /** The unfinished run of it, "" for none. */
    run: string
    /** It was to be started, and a manual run had the checkout. */
    taken: boolean
}

/** The project's tracker file as the New task page shows it. */
export interface Tracker {
    state: 'none' | 'invalid' | 'off' | 'consent' | 'ready'
    /** Why nothing can be read, "" for consent and ready. */
    why: string
    command: string[]
    tools: string[]
    hosts: string[]
    reads: string[]
    /** Names what a yes allows; the yes sends it back. */
    digest: string
    pattern: string
}

/** What came of reading an issue. */
export interface IssueAnswer {
    state: 'found' | 'consent' | 'refused'
    message: string
    number: string
    title: string
    goal: string
    notes: string[]
    /** Names what was kept of the issue, "" when nothing was. The form sends it back. */
    card: string
}

/** The issue of a task as its run's page has it; readAt is null when nothing was kept, and why says so. */
export interface IssueSeen {
    number: string
    readAt: string | null
    why: string
}

/** One difference between the reading for the task and the one of now. */
export interface IssueChanged {
    what: string
    kind: 'edited' | 'new' | 'removed'
    then: string
    now: string
    hidden: boolean
}

/** What came of checking an issue for changes. */
export interface CheckAnswer {
    state: 'same' | 'changed' | 'unsure' | 'consent' | 'refused'
    message: string
    changes: IssueChanged[]
    unsure: string[]
}

/** One thing a queued task waits for. */
export interface QueueWait {
    /** What waits: "task:<id>", or "epic:<spec>" for a wait of the task's epic. */
    ref: string
    /** What it waits for, as the queue names it. */
    on: string
    state: string
    /** The stop the wait stands behind, "" when it resolves itself. */
    stop: string
    reason: string
}

export interface QueueItem {
    id: string
    title: string
    goal: string
    class: string
    /** "-" or the epic the task stands on. */
    level: string
    /** "0" to "5", or "-". */
    priority: string
    /** Why it may not be taken now, "" when it may; why says it in words. */
    hold: string
    why: string
    started: boolean
    /** A prune would take it out. */
    finished: boolean
    /** A pause was asked for, which a cancel takes back. */
    pauseAsked: boolean
    /** A pause stands for its run, honoured or not yet. */
    runPaused?: boolean
    /** The pause its run waits at, which a resume names. */
    paused?: { node: string; stop: number } | null
    /** Where it waits on Jig's staging flow: "review", "staging" or "". */
    parked?: string
    /** The unfinished run of Reel, "" for none, and its mode. */
    run: string
    mode: string
    waits: QueueWait[]
    /** Its run whose stages are over while something of it goes on, "" for none. */
    last?: string
    /** That run asks whether to merge. */
    asks?: boolean
    /** Reel stopped leading the pull request of that run. */
    pullLeft?: PullLeft | null
    /** The card of its issue on the team's board asks for the person's word. */
    card?: boolean
    /** The run whose message to the team about its pull request does, "" for none. */
    message?: string
    /** It is under way and not in the queue. */
    outside?: boolean
}

export interface Queue {
    /** Why the queue cannot be read, "" when it can. */
    error: string
    revision: number
    items: QueueItem[]
    /** The tasks that are under way and not in the queue. */
    beside?: QueueItem[]
    /** The task the advice names, "" with a reason. */
    next: string
    reason: string
    blocked: { id: string; kind: string }[]
    /** The tasks that run alone. */
    alone: string[]
    notQueued: number
    /** The project is on Jig's staging flow. */
    staging?: boolean
}

/** What a project without runs says of its queue. */
export interface FirstRun {
    queue: Queue
    /** Why the next task of the queue cannot be run by hand now, "" when it can. */
    why: string
}

/** An agent's proposal: what it lays ready for the person's press. */
export interface Proposal {
    id: number
    kind: 'answer' | 'cancel_run' | 'send' | 'merge' | 'close_task' | 'autopilot' | 'spec_edit'
    /** The draft of an edit of a specification. */
    spec?: { id: string; commit: string; files: { path: string; before: string; after: string }[] } | null
    run: string
    task: string
    reason: string
    client: string
    madeAt: string
    answers: { id: string; choice: string }[]
    position: '' | 'stops' | 'free'
}
