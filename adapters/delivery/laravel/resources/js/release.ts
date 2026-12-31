// What a project's next release holds: what the handler answers and the words of the page.
import type { Said } from './status'

export interface Change {
    commit: string
    title: string
    /** The number of its request, 0 where the commit names none. */
    request: number
    /** "" where nothing tells which task it was made for. */
    task: string
    at: string
}

export interface Task {
    id: string
    title: string
    /** "0" to "5", or "-". */
    priority: string
    /** Its place among the queued tasks that are not started, 0 for none. */
    place: number
    queued: boolean
    started: boolean
    hold: string
    run: string
    mode: string
    /** The tasks it waits for itself. */
    after: string[]
    /** The state of the release's wait for it, "" for a task it does not wait for. */
    state: string
}

export interface Plan {
    task: string
    /** All it was made to wait for; waits are those not merged. */
    chosen: number
    waits: Task[]
    others: string[]
    /** The release is under way, and its plan is not changed any more. */
    started: boolean
    /** It is out of the queue and not given up: a drop finishes it. */
    left: boolean
}

export interface Read {
    error: string
    /** Why the default branch was not read, "" when it was. */
    why: string
    stale: boolean
    /** "" where no branch was read at all. */
    commit: string
    /** The commit that brought the last release, "" when there is none. */
    released: string
    /** The last release is one Reel merged, also where no commit is shown for it. */
    recorded: boolean
    tag: { name: string; number: string; at: string } | null
    /** The last release is merged and not tagged: tag is that of the one before. */
    untagged: boolean
    described: boolean
    prefixes: string[]
    changes: Change[]
    plan: Plan | null
    queue: Task[]
    queueError: string
    /** The queue's, which a change of the plan answers with. */
    revision: number
    /** The name the task of a plan would have, "" while one is planned. */
    next: string
    /** The run that prepares the release or has sent it. */
    run: ReleaseRun | null
    /** Reel's own merges are held; until is the zero time while the release is being prepared. */
    held: { until: string } | null
    /** The last run of the planned release, where that one failed. */
    failed: { id: string; reason: string } | null
}

export interface Line {
    commit: string
    line: string
    leftOut: string
    changed: boolean
}

export interface ReleaseRun {
    id: string
    node: string
    stop: number
    status: string
    need: string
    /** More of the need, "" where there is nothing more. */
    reason: string
    stage: string
    base: string
    last: string
    /** The changes the notes were to account for. */
    told: { commit: string; title: string; task: string; request: number }[]
    number: string
    questions: { id: string; text: string; options: string[]; steps: string[]; recommended: string; reason: string }[]
    section: string
    lines: Line[]
    numberFile: string
    notesFile: string
    tagRule: string
    tag: string
    document: string
    /** What that document says raises the number. */
    raises: string
    earlier: string
    request: string
    left: string
    merged: boolean
    again: boolean
    /** The request waits for Reel to merge it. */
    open: boolean
    branch: string
    /** It is not known whether the request was merged. */
    unknown: boolean
}

/** A line of the rules that the project shows in two ways, or none. */
export interface Choice {
    id: string
    text: string
    options: { value: string; label: string }[]
    recommended: string
}

/** What a press that prepares a release would meet now. */
export interface Start {
    /** Why it would be refused, "" where it would not. */
    why: string
    /** The project's settings lift that. */
    settings: boolean
    /** The project has no document of its rules, and they were found in its files. */
    found: boolean
    choices: Choice[]
}

export const numberQuestion = 'release_number'

/**
 * Where the release stands, which says what the page asks of the person:
 * plan - no run holds it; number - the number is asked; writing - agents work; ready - the notes wait
 * for a yes; moved - more was merged since; sent - the request is out and Reel merges it; ended - the
 * run is over and nothing was merged; untagged - merged and not tagged; stopped - the run waits for
 * something its own page shows.
 */
export type State = 'plan' | 'number' | 'writing' | 'ready' | 'moved' | 'sent' | 'ended' | 'untagged' | 'stopped'

export function stateOf(read: Read): State {
    const run = read.run
    if (!run) return 'plan'
    if (run.merged) return read.untagged && run.tagRule ? 'untagged' : 'plan'
    if (run.need === 'question' && run.questions.some((q) => q.id === numberQuestion)) return 'number'
    if (run.status === 'running') return run.stage === 'ship' ? 'sent' : 'writing'
    // A run that is over keeps its ways on, whatever was merged since.
    if (run.status === 'completed' && !run.open) return 'ended'
    if (movedOn(read)) return 'moved'
    if (run.need === 'send') return 'ready'
    if (run.status === 'completed') return 'sent'
    return 'stopped'
}

/** More was merged than the notes of the run tell, and they can be written again. A branch as it was
 * last seen says nothing of that. */
export function movedOn(read: Read): boolean {
    const run = read.run
    return !!run && run.again && !!read.commit && !read.stale && read.commit !== run.base
}

export interface Span {
    text: string
    bold: boolean
    code: boolean
}

/** A block of the notes as the page draws it; raw is its first line without the mark. */
export interface Block {
    kind: 'head' | 'item' | 'text'
    raw: string
    spans: Span[]
}

/** The marks of bold and code of a line, read as text: nothing of the notes is taken as markup. */
export function spans(text: string, bold = false): Span[] {
    return text.split(bold ? /(`[^`]+`)/ : /(\*\*.+?\*\*|`[^`]+`)/).flatMap((part, i) => {
        if (!part) return []
        if (i % 2 === 0) return [{ text: part, bold, code: false }]
        return part.startsWith('`') ? [{ text: part.slice(1, -1), bold, code: true }] : spans(part.slice(2, -2), true)
    })
}

/** The notes as headings, items of one list and lines; an indented line goes on with its item. */
export function notes(section: string): Block[] {
    const found: { kind: Block['kind']; raw: string; text: string }[] = []
    for (const line of section.split('\n')) {
        if (!line.trim()) continue
        const mark = /^(#{1,6}|\s*[-*+]) +/.exec(line)
        const last = found.at(-1)
        if (!mark && /^\s/.test(line) && last?.kind === 'item') last.text += ' ' + line.trim()
        else {
            const raw = mark ? line.slice(mark[0].length) : line.trim()
            found.push({ kind: !mark ? 'text' : mark[1]!.startsWith('#') ? 'head' : 'item', raw, text: raw })
        }
    }
    return found.map((b) => ({ kind: b.kind, raw: b.raw, spans: spans(b.text) }))
}

const said = (icon: Said['icon'], label: string, tone: Said['tone']): Said => ({ icon, label, tone })

export const merged = said('completed', 'Merged', 'quiet')

/** How a task that the release waits for, or could, stands. */
export function standing(t: Task): Said {
    if (t.state === 'broken') return said('cancelled', 'Closed without a merge', 'quiet')
    if (t.hold === 'stopped') return said('waiting', 'Waiting for you', 'wait')
    if (t.hold === 'paused') return said('paused', 'Paused', 'quiet')
    if (t.started) return said('running', t.run && t.hold === 'in_progress' ? 'Running' : 'Under way', 'run')
    return said('pending', t.queued ? 'In the queue' : 'Not in the queue', 'quiet')
}

const ordinals = ['First', 'Second', 'Third', 'Fourth', 'Fifth', 'Sixth', 'Seventh', 'Eighth', 'Ninth', 'Tenth']

/** What stands beside the status of a task; its place in the queue is said of one the release waits for. */
export function detail(t: Task): string {
    if (t.state === 'broken') return 'It was given up or is gone'
    const priority = t.queued && t.priority !== '-' ? 'P' + t.priority : ''
    const by = t.run ? (t.mode === 'manual' ? 'Manual' : 'Autopilot') : t.started ? 'In Jig' : ''
    if (!by && t.after.length) return 'Waits for ' + t.after.join(', ')
    const place = !by && t.state && t.place ? (ordinals[t.place - 1] ?? 'Number ' + t.place) + ' in the queue' : ''
    return [by || place, priority].filter(Boolean).join(', ')
}

export interface Step {
    name: string
    /** Who does it, or what came of it once it is done. */
    said: string
    at: 'done' | 'now' | 'ahead'
}

/** The four steps of a release: what is behind, which one it is at and who does the next. */
export function steps(read: Read): Step[] {
    const state = stateOf(read)
    const run = state === 'plan' ? null : read.run
    const early = run?.number ? 2 : 1
    const now = { plan: 0, number: 1, writing: early, ready: 2, moved: 2, sent: 3, ended: 3, untagged: 3, stopped: run?.stage === 'ship' ? 3 : early }[state]
    const told = run?.told.length ?? 0
    const list = [
        { name: 'What goes in', said: 'you choose', done: told === 1 ? '1 change' : told + ' changes' },
        { name: 'Number', said: state === 'writing' && now === 1 ? 'an agent proposes' : 'you choose', done: run?.number ?? '' },
        { name: 'Notes', said: state === 'ready' ? 'you read them' : 'an agent writes', done: 'written' },
        { name: 'Release', said: run?.merged ? 'merged' : 'after your yes', done: '' },
    ]
    return list.map((s, i) => ({ name: s.name, said: i < now ? s.done : s.said, at: i < now ? 'done' : i === now ? 'now' : 'ahead' }))
}

/** What is done and what is left once a release was sent. */
export function wayOut(read: Read): { name: string; icon: Said['icon'] }[] {
    const run = read.run!
    const sent = !!run.request
    return [
        { name: sent ? 'Sent' : 'Being sent', icon: sent ? 'completed' : 'running' },
        { name: run.merged ? 'Checks passed' : 'Checks run', icon: run.merged ? 'completed' : sent ? 'running' : 'pending' },
        { name: 'Merged', icon: run.merged ? 'completed' : 'pending' },
        ...(run.tagRule ? [{ name: 'Tagged', icon: 'pending' as const }] : []),
    ]
}
