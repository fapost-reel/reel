// The specifications of a project: what the handler answers, the words of an item, and the edits of a
// roadmap that wait to be sent.
import { ref } from 'vue'
import type { ForgeWords } from './forge'
import type { SetState } from './knowledge'
import type { Said } from './status'
import type { Level } from './types'

/** The earlier set that keeps an item from being edited, with what it does to the item. */
export interface Held {
    action: 'file' | 'check'
    task: string
    url: string
    number: number
    branch: string
    underWay: boolean
}

export interface Item {
    handle: string
    /** The item as a sending gives it back, "" where it is no text and so cannot be. */
    text: string
    title: string
    goal: string
    task: string
    after: string[]
    wave: number
    checked: boolean
    done: boolean
    fog: boolean
    /** What the wave plan says it waits for or may do next, "" without one. */
    next: string
    /** The task's folder is there, with what its state says. */
    there: boolean
    /** Why the state of a task that is there cannot be read, "" when it can. */
    unreadable: string
    status: string
    started: boolean
    paused: boolean
    autopilot: string
    answered: boolean
    /** The status of Reel's unfinished run of the task, "completed" for one whose work is not merged, "" for neither. */
    run: string
    /** Its task, or the one a set filed for it, is in the queue. */
    queued: boolean
    held: Held | null
}

export interface Phase {
    /** -1 for a section that is no phase. */
    phase: number
    title: string
    done: number
    total: number
    filed: number
    fog: number
    items: Item[]
}

export interface Spec {
    id: string
    title: string
    summary: string
    /** Why it cannot be shown, "" when it can. */
    broken: string
    text: string
    hasText: boolean
    epic: boolean
    hasWaves: boolean
    waves: { number: number; state: 'merged' | 'open' | 'waiting' }[]
    problems: { wave: number; why: string; entry: string }[]
    phases: Phase[]
    /** Why the roadmap is not Reel's to edit now, "" when it is. */
    blocked: string
    /** The tasks filed for this roadmap that no item of it names. */
    unnamed: string[]
}

export interface Read {
    error: string
    stale: boolean
    /** Origin is of no forge Reel knows: why the branch is stale. */
    noForge: boolean
    why: string
    commit: string
    level: Level
    /** Why no set of roadmap edits can be sent now, "" when one can. */
    unsendable: string
    /** The earlier sets that are under way or still hold an item. */
    holding: string[]
    specs: Spec[]
}

/** The last set of roadmap edits, as the page's own props have it. */
export interface SentSet {
    id: string
    state: SetState
    underWay: boolean
    reason: string
    url: string
    number: number
    branch: string
    command: string
    at: string
    changedAt: string
    edits: { spec: string; handle: string; action: 'file' | 'check'; task: string }[]
}

const said = (icon: Said['icon'], label: string, tone: Said['tone']): Said => ({ icon, label, tone })

/** The word of an item. What Reel or Jig's files say of a task counts only while it is not done. */
export function word(i: Item): Said {
    if (i.held?.action === 'file' && !i.task) return said('ready', 'Filed, not in the roadmap yet', 'plain')
    if (i.checked) return said('completed', 'Done', 'plain')
    if (i.done) return said('completed', 'Merged, not checked', 'plain')
    if (i.run === 'completed') return said('completed', 'Not merged yet', 'plain')
    if (i.run) return said('running', 'Under way', 'run')
    if (!i.task) return said('pending', i.fog ? 'Fog' : 'Not filed', 'quiet')
    if (!i.there) return said('pending', 'Filed, no task here', 'quiet')
    if (i.unreadable) return said('failed', 'Cannot be read', 'fail')
    if (i.status === 'abandoned') return said('cancelled', 'Abandoned', 'quiet')
    if (i.status === 'archived') return said('cancelled', 'Archived', 'quiet')
    if (i.paused) return said('paused', 'Paused', 'plain')
    if (i.status === 'active' && !i.started) return said('ready', 'Filed, not started', 'plain')
    return said('running', 'Under way', 'run')
}

const list = (words: (string | number)[]) =>
    words.length < 2 ? words.join('') : words.slice(0, -1).join(', ') + ' and ' + words.at(-1)

function underWay(i: Item) {
    if (i.run === 'waiting') return 'Its run in Reel waits for you.'
    if (i.run === 'ready') return 'Its run in Reel waits for a free place.'
    if (i.run === 'completed') return 'Its run in Reel is over. Its work is not merged yet.'
    if (i.run) return 'Reel is running it.'
    if (i.unreadable) return i.unreadable[0]!.toUpperCase() + i.unreadable.slice(1) + '.'
    if (i.autopilot === 'stopped' && !i.answered) return 'Its run in Jig stopped and waits for an answer there.'
    return ''
}

function planned(spec: Spec, i: Item) {
    if (i.fog && !i.task) return 'Not clear enough to be a task yet.'
    switch (i.next) {
        case 'wait': {
            const before = spec.waves.filter((w) => w.number < i.wave && w.state !== 'merged').map((w) => w.number)
            return `Wave ${i.wave} of the plan opens after wave${before.length > 1 ? 's' : ''} ${list(before)}.`
        }
        case 'file':
            return `Nothing holds it. Wave ${i.wave} is open.`
        case 'start':
            return `May start now. Wave ${i.wave} is open.`
        case 'unscheduled':
            return 'In no wave of the plan.'
        case 'find':
            return 'Its task has no folder in this project.'
        case 'abandoned':
            return 'The task was given up.'
        case 'unarchive':
            return 'The task is archived.'
    }
    return ''
}

/** Why an item stands where it does, "" when its word says all. */
export function why(spec: Spec, i: Item) {
    if (i.checked) return ''
    if (i.done) return 'The task is merged. The roadmap still shows the item open.'
    const after = i.after.length ? `After ${i.after.join(', ')}.` : ''
    return [underWay(i), planned(spec, i), after].filter(Boolean).join(' ')
}

export const items = (spec: Spec) => spec.phases.flatMap((p) => p.items)

export function counts(spec: Spec) {
    const sum = (of: (p: Phase) => number) => spec.phases.reduce((n, p) => n + of(p), 0)
    const done = sum((p) => p.done)
    const total = sum((p) => p.total)
    const filed = sum((p) => p.filed)
    const fog = sum((p) => p.fog)
    // As `jig spec list` counts it: a task another item of it is checked for is not behind.
    const checked = new Set(items(spec).filter((i) => i.checked).map((i) => i.task))
    const behind = items(spec).filter((i) => !i.checked && i.done && !checked.has(i.task)).length
    return { done, total, filed, fog, notFiled: total - done - filed - fog, behind }
}

/** What the plan lets be filed or started now, with the first phase that has some. */
export function nextUp(spec: Spec) {
    const of = (i: Item) => !i.run && (i.next === 'file' || i.next === 'start')
    const phase = spec.phases.findIndex((p) => p.items.some(of))
    return { titles: items(spec).filter(of).map((i) => i.title), at: phase, phase: spec.phases[phase]?.phase ?? -1 }
}

/** Whether a phase stands open before the person says otherwise: something in it moves or may. */
export const opens = (spec: Spec, p: Phase) =>
    p.items.some((i) => !i.checked && (!spec.hasWaves || i.done || !!i.run || !!i.task || i.next === 'file' || i.next === 'start'))

export const phaseName = (p: Phase) => (p.phase >= 0 ? `Phase ${p.phase}${p.title ? ': ' + p.title : ''}` : p.title || 'Before the first phase')

/** What may be asked of an item, "" for nothing. */
export function offered(i: Item): 'file' | 'check' | '' {
    if (!i.text || i.held) return ''
    if (!i.task) return i.checked ? '' : 'file'
    return i.done && !i.checked ? 'check' : ''
}

/** An edit of an item that waits to be sent, with the item as the person was shown it. */
export interface Mark {
    action: 'file' | 'link' | 'check'
    handle: string
    /** The item's title, so that one that is gone can still be named. */
    heading: string
    text: string
    phase: number
    checked: boolean
    task: string
    /** Of a task to be filed. */
    title: string
    id: string
    goal: string
    priority: number
    /** The task that is there, of a link. */
    linked: string
}
/** The marks of one specification, by the item's handle, in the order they were made. */
export type Marks = Record<string, Mark>

export const markOf = (action: Mark['action'], phase: number, i: Item, more: Partial<Mark> = {}): Mark => ({
    action, handle: i.handle, heading: i.title, text: i.text, phase, checked: i.checked, task: i.task,
    title: '', id: '', goal: '', priority: 0, linked: '', ...more,
})

/** The task a mark names on its item. */
export const named = (m: Mark) => (m.action === 'link' ? m.linked : m.id)

export interface Wait {
    name: string
    /** How the queue stands to it: held back for a queued or a filed task, or not at all. */
    kind: 'queued' | 'filed' | 'linked' | 'merged' | 'unqueued' | 'unfiled' | 'unknown'
    /** The task to be waited for, "" for none. */
    task: string
}

// As a wave entry is compared with a title: no backticks, one space, A to Z folded.
const norm = (s: string) => s.replaceAll('`', '').replace(/[ \t\n\v\f\r]+/g, ' ').trim().replace(/[A-Z]/g, (c) => c.toLowerCase())

/** What the item's "(after: …)" asks to be waited for, over the roadmap and the marks. */
export function waits(spec: Spec, item: Item, marks: Marks): Wait[] {
    return item.after.map((name): Wait => {
        const hits = items(spec).filter((i) => i !== item && (norm(i.title) === norm(name) || (i.task && i.task === name.replaceAll('`', ''))))
        const [other] = hits
        if (!other || hits.length > 1) return { name, kind: 'unknown', task: '' }
        const mark = marks[other.handle]
        if (mark?.action === 'file') return { name, kind: 'filed', task: mark.id }
        if (other.checked || other.done) return { name, kind: 'merged', task: '' }
        if (mark?.action === 'link') return { name, kind: 'linked', task: mark.linked }
        const task = other.task || (other.held?.task ?? '')
        if (!task) return { name, kind: 'unfiled', task: '' }
        return { name, kind: other.queued ? 'queued' : 'unqueued', task }
    })
}

/** The tasks to send as waited for. The server drops those the queue cannot hold by then. */
export const after = (w: Wait[]) => [...new Set(w.map((x) => x.task).filter(Boolean))].map((task) => ({ task }))

export type Fell = 'gone' | 'epic' | 'changed' | 'held' | 'unmerged' | 'filed'
export const fell: Record<Fell, string> = {
    gone: 'it is not there any more, or its text was changed',
    epic: 'its roadmap is on an epic now',
    changed: 'it was changed',
    held: 'an earlier set holds it',
    unmerged: 'its task is not known to have merged',
    filed: 'a task of that id is filed already, so link it',
}

/** The one rule for marks: which of them a new reading leaves, and why each other one fell. */
export function settle(marks: Marks, spec: Spec | undefined) {
    const kept: Marks = {}
    const fallen: { heading: string; why: Fell }[] = []
    for (const mark of Object.values(marks)) {
        // A specification that cannot be read says nothing about its items.
        if (spec?.broken) {
            kept[mark.handle] = mark
            continue
        }
        const phase = spec?.phases.find((p) => p.items.some((i) => i.handle === mark.handle))
        const i = phase?.items.find((i) => i.handle === mark.handle)
        const why: Fell | '' = spec?.epic
            ? 'epic'
            : !i
              ? 'gone'
              : i.text !== mark.text || phase!.phase !== mark.phase || i.task !== mark.task || i.checked !== mark.checked
                ? 'changed'
                : i.held
                  ? 'held'
                  : mark.action === 'check' && !i.done
                    ? 'unmerged'
                    : mark.action === 'file' && spec!.unnamed.includes(mark.id)
                      ? 'filed'
                      : ''
        if (why) fallen.push({ heading: mark.heading, why })
        else kept[mark.handle] = mark
    }
    return { kept, fallen }
}

/** The marks of a project by specification, kept in the tab: the page reloads by itself when Reel restarts. */
export function useMarks(project: string) {
    const key = 'reel.roadmap.' + project
    const whole = (m: Partial<Mark> | null): m is Mark =>
        !!m && ['file', 'link', 'check'].includes(m.action!) && [m.handle, m.heading, m.text, m.task, m.title, m.id, m.goal, m.linked].every((v) => typeof v === 'string') &&
        typeof m.phase === 'number' && typeof m.priority === 'number' && typeof m.checked === 'boolean'
    const read = (): Record<string, Marks> => {
        try {
            const kept = JSON.parse(sessionStorage.getItem(key) ?? '{}') as Record<string, Record<string, Partial<Mark> | null>>
            return Object.fromEntries(Object.entries(kept).map(([spec, marks]) => [spec, Object.fromEntries(Object.entries(marks).filter((e): e is [string, Mark] => whole(e[1])))]))
        } catch {
            // No storage, or something else under this name: nothing is marked.
            return {}
        }
    }
    const marks = ref(read())

    // At once: the page may be gone or reloaded before the next tick.
    function set(spec: string, next: Marks) {
        const all = { ...marks.value, [spec]: next }
        if (!Object.keys(next).length) delete all[spec]
        marks.value = all
        try {
            if (Object.keys(all).length) sessionStorage.setItem(key, JSON.stringify(all))
            else sessionStorage.removeItem(key)
        } catch {
            // Without storage the marks last as long as the page does.
        }
    }

    return { marks, set }
}

export const changes = (n: number) => n + (n === 1 ? ' change' : ' changes')

/** What the bar says of the marks of a specification. */
export function summary(marks: Mark[], level: Level, forge: ForgeWords) {
    const count = (action: Mark['action'], one: string, many: string) => {
        const n = marks.filter((m) => m.action === action).length
        return n ? n + ' ' + (n === 1 ? one : many) : ''
    }
    const what = [count('file', 'task to file', 'tasks to file'), count('link', 'task to link', 'tasks to link'), count('check', 'item to check', 'items to check')]
    const goes: Record<Level, string> = {
        ask: 'the roadmap goes as far as the level of the project says',
        commit: 'the roadmap stays as a commit in a branch of your repository',
        branch: `the roadmap goes as one pushed branch, with no ${forge.request}`,
        pull_request: `the roadmap goes as one ${forge.request} for you to merge`,
        merge: `the roadmap goes as one ${forge.request}`,
    }
    const roadmap = marks.some((m) => m.action === 'file') ? 'The tasks go into the queue at once, ' + goes[level] : goes[level][0]!.toUpperCase() + goes[level].slice(1)
    return what.filter(Boolean).join(', ') + '. ' + roadmap + '.'
}
