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

export type ColumnKey = 'needs' | 'progress' | 'review' | 'staging' | 'backlog' | 'paused'
export interface Column {
    key: ColumnKey
    title: string
    /** Said where it holds nothing. */
    none: string
    items: QueueItem[]
}

/** The page paused it, or asked for that, so the page takes it back; a task paused in Jig is brought back there. */
export const resumable = (item: QueueItem) => item.pauseAsked || !!item.runPaused
const isPaused = (item: QueueItem) => item.hold === 'paused' || resumable(item)
/** Something beside its run asks for the person's word, whatever the run does. */
const asksBeside = (item: QueueItem) => !isPaused(item) && !!(item.card || item.message)
/** The run its name leads to: where the question is that the queue tells of, else the one that goes on. */
export const runOf = (item: QueueItem) => (asksBeside(item) && !item.card && item.message) || item.run || item.last
/** Whether a pause can be asked or taken back here. Where only a merge or a script is ahead, no pause of the queue would hold it. */
export const pausable = (item: QueueItem) => resumable(item) || (item.hold !== 'paused' && !(item.started && item.last && !item.run))

/** The column a task stands in, told by its state alone; the first that fits, in Jig UI's order. */
export function columnOf(item: QueueItem): ColumnKey {
    if (isPaused(item)) return 'paused'
    if (asksBeside(item)) return 'needs'
    if (!item.started) return 'backlog'
    if (item.asks || item.pullLeft?.waits || item.hold in stops) return 'needs'
    if (item.parked === 'review') return 'review'
    return item.parked === 'staging' ? 'staging' : 'progress'
}

/** Every unfinished task of the board: those of the queue in its own order, then those under way beside it. */
export const onBoard = (queue: Queue) => [...queue.items.filter((i) => !i.finished), ...(queue.beside ?? [])]

/** The board: each of its tasks in one column. Review and staging are of Jig's staging flow. */
export function columns(queue: Queue): Column[] {
    const live = onBoard(queue)
    const all: Omit<Column, 'items'>[] = [
        { key: 'needs', title: 'Waiting for you', none: 'Nothing needs you.' },
        { key: 'progress', title: 'In progress', none: 'Nothing is in progress.' },
        { key: 'review', title: 'Review', none: 'Nothing waits for a review.' },
        { key: 'staging', title: 'On staging', none: 'Nothing is on staging.' },
        { key: 'backlog', title: 'Backlog', none: 'No task waits for its turn.' },
        { key: 'paused', title: 'Paused', none: 'Drop a task here to pause it.' },
    ]
    return all.filter((c) => queue.staging || (c.key !== 'review' && c.key !== 'staging'))
        .map((c) => ({ ...c, items: live.filter((i) => columnOf(i) === c.key) }))
}

/** The next task of a column a press takes this one past; one of another epic, or one started, is no neighbour. */
export function stepIn(column: Column, item: QueueItem, by: -1 | 1): Move | undefined {
    if (item.started) return
    const own = column.items.filter((i) => !i.started && i.level === item.level)
    const other = own[own.findIndex((i) => i.id === item.id) + by]
    return other && beside(item, other, by > 0)
}

/** Whether a drop on a column pauses the task, from any other, or takes its pause back, out of Paused. */
export const turnsPause = (item: QueueItem, to: ColumnKey) => pausable(item) && (columnOf(item) === 'paused') !== (to === 'paused')

/** Whether a drop on a column starts a run of the task: one that nobody has begun, brought to what is in progress. */
export const startsRun = (item: QueueItem, to: ColumnKey) => to === 'progress' && !item.started

/** Whether a task is offered to be run by hand: one nobody has begun or paused. */
export const runnable = (item: QueueItem) => !item.started && !item.finished && item.hold !== 'paused' && !item.pauseAsked

/** What a start by hand would pass over, "" for nothing: the queue's order binds the autopilot, not the person. */
export function passes(item: QueueItem, queue: Queue): string {
    const waits = unmet(item).map((w) => `${target(w.on)}, which ${how(w)}`)
    if (waits.length) return `${item.id} waits for ${waits.join(', and for ')}.`
    if (item.hold === 'stub') return `${item.id} has no goal yet, so its agent has little to go by. Write one in its task.md.`
    return queue.alone.length ? `${queue.alone.join(', ')} is a hotfix and runs alone.` : ''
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
    if (asksBeside(item)) return said('waiting', 'Waiting for you', 'wait')
    if (item.started) {
        if (item.asks || item.hold === 'stopped') return said('waiting', 'Waiting for you', 'wait')
        if (item.hold === 'paused') return said('pause', 'Paused', 'quiet')
        // One that the person chose to leave open runs nothing.
        if (item.pullLeft?.looks) return said('pending', 'Waits', 'quiet')
        if (item.pullLeft) return item.pullLeft.waits ? said('waiting', 'Waiting for you', 'wait') : said('pause', 'Held', 'quiet')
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
    if (asksBeside(item)) return item.card ? 'The card of its issue asks for your word.' : 'A message to the team asks for your word.'
    if (item.started) {
        if (item.pauseAsked) return 'A pause is asked for. Its session in Jig pauses it.'
        if (item.runPaused && item.hold !== 'paused') return item.hold === 'stopped' ? 'Its run waits for you. After your answer it pauses.' : 'It pauses once its stage has ended.'
        if (item.asks) return 'It asks whether to merge.'
        if (item.pullLeft && item.hold !== 'paused') return sentence(item.why) + (item.pullLeft.waits || item.pullLeft.looks ? ' ' + item.pullLeft.do : '')
        if (item.hold === 'stopped' && item.run) return 'Its run waits for you.'
        if (item.parked === 'review') return 'Its pull request into staging waits for a review.'
        if (item.parked === 'staging') return 'It is tried on staging before it goes further.'
        return item.hold === 'in_progress' && !item.last ? '' : sentence(item.why)
    }
    switch (item.hold) {
        case '':
            if (queue.alone.length) return 'Waits for ' + queue.alone[0] + ', the hotfix.'
            if (item.id !== queue.next) return ''
            if (autopilot.position === 'off') return 'The autopilot is off, so nothing starts by itself.'
            if (autopilot.suspended) return 'The autopilot is suspended, so nothing starts until ' + (autopilot.again ? 'what suspended it works again.' : 'you lift that.')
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
