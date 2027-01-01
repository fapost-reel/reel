// The project's scripts that run after a merge or once a pull request is opened, as the settings page
// and a run show them.
import type { Said } from './status'

/** One file of .reel/hooks/, word for word as the default branch holds it. */
export interface ScriptFile {
    path: string
    text: string
}

export type Moment = 'merged' | 'opened'

export interface ListedScript {
    moment: Moment
    path: string
    timeoutMs: number
    ask: boolean
}

/** What the default branch declares, and what the person allowed of it. */
export interface ProjectScripts {
    found: boolean
    /** Why the list cannot be taken, "" when it can. */
    problem: string
    digest: string
    /** The digest is the one the person allowed, and when they last said so. */
    allowed: boolean
    allowedAt: string | null
    scripts: ListedScript[]
    files: ScriptFile[]
}

export type ScriptState = 'due' | 'held' | 'running' | 'done' | 'failed' | 'stopped' | 'unknown' | 'left'

/** One script of one moment of a run. */
export interface MergeScript {
    moment: Moment
    path: string
    state: ScriptState
    /** Why it is held: "changed", "off", "asks", "old" or "untrusted". */
    held: string
    /** A held one may be started now: the person has allowed the scripts since. */
    may: boolean
    /** Names the state a press answers. */
    seq: number
    timeoutMs: number
    started: string | null
    ended: string | null
    stopping: boolean
    note: string
    output: string
}

/** Why the scripts of one moment could not be listed. */
export interface ScriptProblem {
    moment: Moment
    text: string
    /** Names the state a press on the problem answers; left once the person said it may stay so. */
    seq: number
    left: boolean
}

export interface MergeScripts {
    problems: ScriptProblem[]
    list: MergeScript[]
}

export interface ScriptLine {
    said: Said
    detail: string
    /** The buttons, in their order. */
    actions: ('leave' | 'run' | 'again' | 'stop')[]
    /** A link to the settings, where the scripts are allowed. */
    look: boolean
}

/** A length of time in words: "2 s", "1 min 10 s", "1 h 2 min". */
export function span(ms: number): string {
    const seconds = Math.max(0, Math.floor(ms / 1000))
    const [h, m, s] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    if (h > 0) return h + ' h' + (m ? ' ' + m + ' min' : '')
    if (m > 0) return m + ' min' + (s ? ' ' + s + ' s' : '')
    return s + ' s'
}

/** The time a script may take, in minutes where they are whole. */
export const limit = (ms: number) => (ms % 60_000 === 0 ? ms / 60_000 + ' min' : span(ms))

/** "24 December, 21:40". */
export const moment = (when: string | null) =>
    when ? new Date(when).toLocaleDateString('en-GB', { day: 'numeric', month: 'long' }) + ', ' + at(when) : ''

const at = (moment: string | null) => (moment ? new Date(moment).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }) : '')
const took = (s: MergeScript) => (s.started && s.ended ? span(Date.parse(s.ended) - Date.parse(s.started)) : '')

const said = (icon: Said['icon'], label: string, tone: Said['tone']): Said => ({ icon, label, tone })
const waits = (label: string) => said('waiting', label, 'wait')

/** What a row of a run says of a script; now is the server's time as it passes. */
export function line(s: MergeScript, now: number): ScriptLine {
    const out = (status: Said, detail: string, actions: ScriptLine['actions'] = [], look = false) => ({ said: status, detail, actions, look })
    switch (s.state) {
        case 'due':
            return out(said('pending', 'In line', 'quiet'), 'one script of a project runs at a time')
        case 'running': {
            const whole = s.timeoutMs % 60_000 === 0 ? String(s.timeoutMs / 60_000) : span(s.timeoutMs)
            const detail = s.stopping ? 'stopping' : s.started ? span(now - Date.parse(s.started)) + ' of ' + whole : ''
            return out(said('running', 'Running', 'run'), detail, s.stopping ? [] : ['stop'])
        }
        case 'done':
            // Grey: green is kept for accepted work.
            return out(said('completed', 'Done', 'plain'), [at(s.ended), 'took ' + took(s)].join(', '))
        case 'failed':
            return out(said('failed', 'Failed', 'fail'), [s.note, at(s.ended)].filter(Boolean).join(', '), ['leave', 'again'])
        case 'stopped':
            return out(said('cancelled', 'Stopped by you', 'quiet'), 'after ' + took(s), ['again'])
        case 'unknown':
            return out(said('unknown', 'Unknown', 'unknown'), s.note || 'Reel stopped while it ran. It may have done its work.', ['leave', 'again'])
        case 'left':
            return out(said('cancelled', 'Left', 'quiet'), 'you said it need not run')
        default:
            if (s.held === 'asks') return out(waits('Waits for you'), 'it asks before every start', ['leave', 'run'])
            if (s.held === 'untrusted') {
                return out(waits('Not started'), 'you did not trust this project then', s.may ? ['leave', 'run'] : ['leave'], !s.may)
            }
            if (s.held === 'old') {
                const old = s.moment === 'opened' ? 'it was opened more than a day ago' : 'the merge is more than a day old'
                return out(waits('Waits for you'), old, ['leave', 'run'])
            }
            return out(
                waits('Not started'),
                s.held === 'off' ? 'you turned the scripts off' : 'the scripts changed after you allowed them',
                s.may ? ['leave', 'run'] : ['leave'],
                !s.may,
            )
    }
}

/** The word of a run in the list, when one of its scripts wants a person. */
export function mark(value: string | undefined): Said | null {
    if (value === 'failed') return said('failed', 'script failed', 'fail')
    if (value === 'unknown') return said('unknown', 'script outcome unknown', 'unknown')
    return value === 'waits' ? waits('script waits for you') : null
}
