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
