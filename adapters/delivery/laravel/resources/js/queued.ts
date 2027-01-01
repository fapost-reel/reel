// What the New task page says about the checkout and the queue.
import type { ForgeWords } from './forge'
import { levels } from './levels'
import type { Autopilot, Queued, RunEntry, Routes } from './types'

const unfinished = ['running', 'waiting', 'ready']

/** The manual run in the checkout, if one is not finished. */
export const manualRun = (runs: RunEntry[]) => runs.find((run) => run.inCheckout && unfinished.includes(run.status))

export function stagesOf(routes: Routes, name: string, depth = '') {
    const route = routes.classes.find((c) => c.class === name)
    return (depth === 'lean' || depth === 'hotfix' ? route?.[depth] : undefined) ?? route?.stages ?? []
}

/** Whether there is a route for the class; for a task with none, the class is judged first and any will do. */
export const runnable = (routes: Routes, name: string) =>
    name ? stagesOf(routes, name).length > 0 : routes.classes.some((c) => stagesOf(routes, c.class).length > 0)

/** Why the task went to the queue, and the one thing that says what becomes of it. */
export function afterQueue(queued: Queued, routes: Routes, autopilot: Autopilot, forge: ForgeWords): string {
    const first = queued.taken
        ? 'A manual run works in the checkout, so ' + queued.id + ' went to the queue instead of starting.'
        : queued.id + ' is in the queue.'
    return first + ' ' + next(queued, routes, autopilot, forge)
}

function next(queued: Queued, routes: Routes, autopilot: Autopilot, forge: ForgeWords): string {
    if (queued.run) return 'A run of it is under way.'
    if (queued.why) return 'The autopilot leaves it: ' + queued.why.replace(/\.$/, '') + '.'
    // Routes that cannot be read say nothing about this one.
    if (!routes.error && !runnable(routes, queued.class))
        return 'There is no route' + (queued.class ? ' for ' + queued.class : '') + ' in this project yet, so the autopilot cannot run it.'
    if (autopilot.position === 'off') return 'The autopilot is off, so nothing starts it by itself. Switch it on, or start it with Run a task.'
    if (autopilot.suspended) return 'The autopilot is suspended, so nothing starts it until ' + (autopilot.again ? 'what suspended it works again.' : 'you lift that.')
    if (autopilot.reach === 'ask') return 'The autopilot takes it when its turn comes, and every run shows what it would send and waits for your yes.'
    const level = levels(forge).find((l) => l.level === autopilot.reach)?.name
    return 'The autopilot takes it when its turn comes and goes as far as ' + level + ', without asking you.'
}
