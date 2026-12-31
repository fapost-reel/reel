// The rows of the route table: what each one says in words and where its bars stand.
import { duration } from './format'
import { bar, duration as lasted, scale, type Bar, type Scale } from './timeline'
import { execution, outsideStatus, type Said } from './status'
import type { Card } from './board'
import type { Outside, RouteAttempt, Run, Span, Stage, Sum, Waiting } from './types'

export interface Row {
    key: string
    stage: string
    /** The node of the row, or "" for a stage not started. */
    node: string
    /** Set for the row of one attempt, under its node's. */
    attempt?: RouteAttempt
    said: Said
    /** "round 2", "round 2, answered", "from the run before" or "". */
    note: string
    tokens: Sum | null
    /** The time worked, or null when there is none to show. */
    ms: number | null
    /** How many attempts ran for a time nobody knows. */
    unknown: number
    bars: Bar[]
    /** The words beside the last bar, and of a stage outside Reel, which has no bar, all there is. */
    label: string
    words: string
    /** What else is known of a stage outside: the rounds of the review, whose turn it is, where the card is. */
    more?: string[]
}

export function spans(stages: Stage[]): Span[] {
    return stages.flatMap((s) => s.nodes).flatMap((n) => [...n.waits, ...n.attempts.flatMap((a) => a.span ?? [])])
}

/** The round of a stage's node, said from the second on, and that it grew from an answer to the stage's questions: in few words, for a longer note cuts the stage's name. */
function roundOf(stage: Stage, at: number) {
    if (at === 0) return ''
    const answered = stage.nodes.find((n) => n.id === stage.nodes[at].from)?.wrote === 'questions'
    return 'round ' + (at + 1) + (answered ? ', answered' : '')
}

interface Part {
    span: Span
    wait: boolean
}

function sentence({ span, wait }: Part, b: Bar) {
    const took = b.ms === null ? 'no data on how long' : duration(b.ms)
    if (wait) return (span.open ? 'waiting for you for ' : 'waited for you for ') + took
    if (b.kind === 'running') return 'running for ' + took
    if (b.kind === 'unknown') return 'ended unknown, ' + took
    return (span.outcome === 'failed' || span.outcome === 'cancelled' ? span.outcome : 'completed') + ' in ' + took
}

function timed(on: Scale | null, parts: Part[], now: number) {
    const drawn = parts.flatMap((part) => {
        const b = on && bar(on, part.span, part.wait, now)
        return b ? [{ part, b }] : []
    })
    let ms: number | null = null
    let unknown = 0
    for (const { span, wait } of parts) {
        if (wait) continue
        const one = lasted(span, now)
        if (one === null) unknown++
        else ms = (ms ?? 0) + one
    }
    const last = drawn.at(-1)
    let label = ''
    if (last?.b.kind === 'running') label = 'running ' + duration(last.b.ms!)
    else if (last?.b.kind === 'waiting' && last.part.span.open) label = 'waiting ' + duration(last.b.ms!)
    else if (last?.b.kind === 'failed') label = 'failed'
    else if (last?.b.kind === 'unknown') label = 'no data'
    return { bars: drawn.map((d) => d.b), label, words: drawn.map((d) => sentence(d.part, d.b)).join(', '), ms, unknown }
}

const tokens = (sums: Sum[]) => sums.find((s) => s.metric === 'tokens') ?? null
const ran = (attempt: RouteAttempt): Part[] => (attempt.span ? [{ span: attempt.span, wait: false }] : [])

export function rows(stages: Stage[], now: number): { scale: Scale | null; rows: Row[] } {
    const on = scale(spans(stages), now)
    const out: Row[] = []
    for (const stage of stages) {
        if (stage.nodes.length === 0) {
            const made = stage.before
            out.push({
                key: stage.name, stage: stage.name, node: '', said: execution(made ? 'completed' : 'pending'),
                note: made ? 'from the run before' : '', tokens: null,
                ms: null, unknown: 0, bars: [], label: '', words: made ? 'done in the run before' : 'not started',
            })
            continue
        }
        for (const [i, node] of stage.nodes.entries()) {
            const parts = [...node.attempts.flatMap(ran), ...node.waits.map((span) => ({ span, wait: true }))]
            const whole = timed(on, parts, now)
            out.push({
                key: node.id, stage: stage.name, node: node.id, said: execution(node.status),
                note: node.carried ? 'from the run before' : roundOf(stage, i),
                tokens: tokens(node.sums), ...whole, words: whole.words || (node.carried ? 'done in the run before' : 'has not run'),
            })
            if (node.attempts.length <= 1) continue
            for (const attempt of node.attempts) {
                const one = timed(on, ran(attempt), now)
                out.push({
                    key: attempt.id, stage: stage.name, node: node.id, attempt, said: execution(attempt.status), note: '',
                    tokens: tokens(attempt.sums), ...one, words: one.words || 'did not run',
                })
            }
        }
    }
    return { scale: on, rows: out }
}

/**
 * The rows of the stages outside Reel. They stand apart from the scale: days outside would leave the work no room.
 * review is what is said of the rounds: it stands at the stage an approval ends, once that began. The card is at the
 * stage the run is at, or came to last.
 */
export function rowsOutside(stages: Outside[], completed: boolean, now: number, request: string, review: string[] = [], card?: Card | null): Row[] {
    const none = completed && stages.every((s) => !s.span)
    const reviewed = stages.findLast((s) => s.span && s.signal === 'approved')
    const last = stages.findLast((s) => s.span)
    return stages.map((stage) => {
        const more = stage === reviewed ? [...review] : []
        if (stage === last && card?.column) more.push('card ' + (card.unread ? 'was in ' : 'in ') + card.column)
        const words = stage.span
            ? (stage.span.open ? 'waiting outside for ' : 'completed in ') + duration(lasted(stage.span, now) ?? 0)
            : none ? 'no ' + request + ' was opened' : 'not started'
        return {
            key: 'outside ' + stage.name, stage: stage.name, node: '', said: outsideStatus(stage), note: '', tokens: null,
            ms: null, unknown: 0, bars: [], label: words, words, more,
        }
    })
}

/** The step a run is at: its stage, the node there if there is one yet, and what goes on. */
export interface Step { stage: string; node: string; at: number; kind: 'running' | 'waiting' | 'failed' | 'next' }

/** null for a run that is over, and where the step cannot be told. */
export function stepOf(run: Pick<Run, 'status' | 'need' | 'stages'>, waiting: Pick<Waiting, 'stage' | 'node'> | null): Step | null {
    const { stages, status } = run
    const last = (s: Stage) => s.nodes.at(-1)
    const step = (kind: Step['kind'], found?: Stage): Step | null =>
        found ? { stage: found.name, node: last(found)?.id ?? '', at: stages.indexOf(found) + 1, kind } : null
    const having = (...of: string[]) => stages.find((s) => of.includes(last(s)?.status ?? ''))
    // The wait is written at the node before it, so what the run waits at is asked of the wait itself.
    if (status === 'waiting') {
        const at = waiting && (stages.find((s) => s.name === waiting.stage) ?? stages.find((s) => s.nodes.some((n) => n.id === waiting.node)))
        return step(run.need === 'paused' ? 'next' : 'waiting', at || undefined)
    }
    if (status === 'failed') return step('failed', having('failed', 'unknown'))
    if (status !== 'running' && status !== 'ready') return null
    return step('running', having('running')) ?? step('next', having('pending', 'ready') ?? stages.find((s) => !s.nodes.length))
}
