// The words of the queue page and where a move takes a task.
import type { Said } from './status'
import type { Autopilot, Queue, QueueItem, QueueWait } from './types'

export interface Section {
    /** "0" to "5", "-", or the epic with a dash, for an id of the heading. */
    key: string
    title: string
    epic: boolean
    priority: string
    items: QueueItem[]
}

/** Where a move goes, as the daemon takes it; priority only when it changes, -1 for none. */
export interface Move {
    place: 'top' | 'bottom' | 'before' | 'after'
    anchor?: string
    priority?: number
}

export const name = (priority: string) => (priority === '-' ? 'No priority' : 'P' + priority)
const number = (priority: string) => (priority === '-' ? -1 : Number(priority))

type Counted = Pick<QueueItem, 'started' | 'finished'>
export const underWay = <T extends Counted>(items: T[]) => items.filter((i) => i.started && !i.finished)
export const queued = <T extends Counted>(items: T[]) => items.filter((i) => !i.started && !i.finished)

/**
 * P0 to P5 are always there, also empty, since each is a place to put a task; no priority only
 * with tasks of it. A task on an epic stands with its epic.
 */
export function sections(items: QueueItem[]): Section[] {
    const waiting = queued(items)
    const groups = ['0', '1', '2', '3', '4', '5', '-']
        .map((p) => ({ key: p === '-' ? 'none' : p, title: name(p), epic: false, priority: p, items: waiting.filter((i) => i.level === '-' && i.priority === p) }))
        .filter((g) => g.priority !== '-' || g.items.length)
    const epics = [...new Set(waiting.map((i) => i.level).filter((l) => l !== '-'))].map((level) => ({
        key: level.replace(':', '-'), title: 'Epic ' + level.replace(/^epic:/, ''), epic: true, priority: '',
        items: waiting.filter((i) => i.level === level),
    }))
    return [...groups, ...epics]
}

/** The move beside a neighbour; a priority goes along when theirs is another. */
function beside(item: QueueItem, other: QueueItem, after: boolean): Move {
    const move: Move = { place: after ? 'after' : 'before', anchor: other.id }
    if (other.priority !== item.priority) move.priority = number(other.priority)
    return move
}

const sectionOf = (all: Section[], item: QueueItem) => all.findIndex((s) => s.items.some((i) => i.id === item.id))

/** Where one press takes a task: beside a neighbour, or to the near end of the next group. */
export function step(all: Section[], item: QueueItem, by: -1 | 1): Move | undefined {
    const at = sectionOf(all, item)
    const own = all[at]
    if (!own) return
    const other = own.items[own.items.findIndex((i) => i.id === item.id) + by]
    if (other) return beside(item, other, by > 0)
    const to = all[at + by]
    if (own.epic || !to || to.epic) return
    const near = by < 0 ? to.items.at(-1) : to.items[0]
    if (near) return beside(item, near, by < 0)
    return { place: by < 0 ? 'bottom' : 'top', priority: number(to.priority) }
}

/** Where a task dropped on another goes; a task of an epic stays among its own. */
export function dropOn(item: QueueItem, over: QueueItem, below: boolean): Move | undefined {
    if (over.id !== item.id && over.level === item.level) return beside(item, over, below)
}

/** Where a task dropped on a heading goes: the top of the group. */
export function dropInto(item: QueueItem, to: Section): Move | undefined {
    if (to.epic || item.level !== '-') return
    const first = to.items[0]
    if (first) return first.id === item.id ? undefined : beside(item, first, false)
    return { place: 'top', priority: number(to.priority) }
}

/** The new place of a task, as it is said after a move; was is the priority it had. */
export function placed(items: QueueItem[], id: string, was: string): string {
    const all = sections(items)
    const item = items.find((i) => i.id === id)
    const own = item && all[sectionOf(all, item)]
    if (!item || !own) return ''
    const from = was === item.priority ? '' : ', it was in ' + name(was)
    return `${id} is now ${own.items.findIndex((i) => i.id === id) + 1} of ${own.items.length} in ${own.title}${from}.`
}

/** What a wait is for, by the name a person knows. */
export const target = (on: string) => on.replace(/^task:/, '').replace(/^epic:/, 'the epic ')

export const unmet = (item: QueueItem) => item.waits.filter((w) => w.state !== 'finished')
export const ofEpic = (wait: QueueWait) => wait.ref.startsWith('epic:')

const states: Record<string, string> = {
    finished: 'is done', open: 'is under way', not_started: 'has not started', waiting: 'is stopped',
    broken: 'was given up or is gone', unknown: 'nothing is known of it',
}
const stops: Record<string, string> = { stopped: 'waits for you', stub: 'has no goal yet', version: 'is a release', unreadable: 'cannot be read', not_merged: 'was not merged' }
export const how = (wait: QueueWait) => stops[wait.stop] ?? states[wait.state] ?? wait.state

/** The tasks that wait for this one. */
export const neededBy = (items: QueueItem[], id: string) =>
    items.filter((i) => unmet(i).some((w) => w.on === 'task:' + id)).map((i) => i.id)

/**
 * The tasks this one may be made to wait for: not itself, none it waits for, and none that waits
 * for it, also through others, or they would wait for each other.
 */
export function choices(items: QueueItem[], item: QueueItem): QueueItem[] {
    const reaches = (from: QueueItem | undefined, seen: Set<string>): boolean =>
        !!from && from.waits.some((w) => {
            if (w.on === 'task:' + item.id) return true
            if (seen.has(w.on)) return false
            seen.add(w.on)
            return reaches(items.find((i) => 'task:' + i.id === w.on), seen)
        })
    return items.filter((o) => o.id !== item.id && !o.finished && !item.waits.some((w) => w.on === 'task:' + o.id) && !reaches(o, new Set()))
}

const said = (icon: Said['icon'], label: string, tone: Said['tone']): Said => ({ icon, label, tone })

/** How a task of the queue stands, in one shape and word. */
export function standing(item: QueueItem, queue: Queue): Said {
    if (item.started) {
        if (item.hold === 'stopped') return said('waiting', 'Waiting for you', 'wait')
        if (item.hold === 'paused') return said('pause', 'Paused', 'quiet')
        return item.hold === 'in_progress' || item.hold === 'taken' ? said('running', 'Running', 'run') : said('pause', 'Held', 'quiet')
    }
    switch (item.hold) {
        case '':
            if (queue.alone.length) return said('pending', 'Waits', 'quiet')
            return said('ready', item.id === queue.next ? 'Goes next' : 'Can start', 'plain')
        case 'waiting':
        case 'behind': return said('pending', 'Waits', 'quiet')
        case 'stopped': return said('waiting', 'Waiting for you', 'wait')
        case 'unreadable': return said('unknown', 'Cannot be read', 'unknown')
        case 'paused': return said('pause', 'Paused', 'quiet')
        default: return said('pause', 'Held', 'quiet')
    }
}

const sentence = (text: string) => (text ? text[0].toUpperCase() + text.slice(1).replace(/\.?$/, '.') : '')

/** Why a task stands where it does, beside its waits; "" when they or its status say all. */
export function words(item: QueueItem, queue: Queue, autopilot: Autopilot): string {
    if (item.started) {
        if (item.hold === 'stopped' && item.run) return 'Its run has a question.'
        return item.hold === 'in_progress' ? '' : sentence(item.why)
    }
    switch (item.hold) {
        case '':
            if (queue.alone.length) return 'Waits for ' + queue.alone[0] + ', the hotfix.'
            if (item.id !== queue.next) return ''
            if (autopilot.position === 'off') return 'The autopilot is off, so nothing starts by itself.'
            if (autopilot.suspended) return 'The autopilot is suspended, so nothing starts until you lift that.'
            return 'The autopilot takes it when a place is free.'
        case 'waiting':
        case 'behind':
        case 'epic': return ''
        case 'unreadable':
            return sentence(item.why) + ' Make the file readable, then reload the page. The other tasks go on.'
        case 'stub': return 'It has no goal yet. Write one in its task.md.'
        case 'paused': return item.pauseAsked ? 'Paused by you. The autopilot passes it by.' : 'Paused in Jig. Bring it back with:'
        default: return sentence(item.why)
    }
}

const reasons: Record<string, string> = {
    waiting: 'Every task that could go waits for another.',
    taken: 'A session of Jig works on what is left.',
    in_progress: 'What is left is under way.',
    paused: 'What is left is paused.',
}

/** Why nothing goes next, with what waits for a person. */
export function nothingNext(queue: Queue): string {
    const blocked = queue.blocked.map((b) => `${b.id} (${stops[b.kind] ?? b.kind})`).join(', ')
    const left = queued(queue.items).length ? 'Each says why.' : 'No task is left to take.'
    const why = reasons[queue.reason] ?? (queue.reason === 'blocked' ? '' : left)
    return [why, blocked && 'You are needed for: ' + blocked + '.'].filter(Boolean).join(' ')
}
