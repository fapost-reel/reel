// The specifications of a project: what the handler answers and the words of an item.
import type { Said } from './status'

export interface Item {
    handle: string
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
}

export interface Read {
    error: string
    stale: boolean
    why: string
    commit: string
    specs: Spec[]
}

const said = (icon: Said['icon'], label: string, tone: Said['tone']): Said => ({ icon, label, tone })

/** The word of an item. What Reel or Jig's files say of a task counts only while it is not done. */
export function word(i: Item): Said {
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
