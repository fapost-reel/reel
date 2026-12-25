import type { ForgeWords } from './forge'
import { day, minutes, words } from './format'
import type { Intervention } from './types'

// How a decision about a run reads: who, what, and why.

const names: Record<string, string> = { person: 'You', autopilot: 'Autopilot', reel: 'Reel', external_edit: 'The task’s file' }

export const who = (by: string) => names[by] ?? words(by)

export const when = (at: string) => day(at) + ' ' + minutes(Date.parse(at))

export function what(entry: Intervention, forge: ForgeWords): string {
    const request = forge.request
    const { choice, question } = entry
    switch (entry.kind) {
        case 'pause':
            return choice === 'resume' ? 'resumed the run' : 'paused the run'
        case 'stop':
            return 'stopped the stage'
        case 'retry':
            return 'ran the stage again'
        case 'rework':
        case 'repair':
            return 'sent the change back'
        case 'cancel':
            return 'cancelled the run'
        case 'close':
        case 'run.cancelled':
            return 'closed the run'
        case 'class':
            return 'set the class to ' + choice
        case 'gate':
            return choice === 'approved' ? 'approved the design' : 'sent the design back'
        case 'send':
            return 'sent the work'
        case 'merge':
            return choice === 'merge' ? 'said yes to merging the ' + request : 'left the ' + request + ' open'
        case 'mode':
            return choice === 'free' ? 'let the run go on without stops' : 'had the run stop for questions'
        case 'return':
            return 'gave the task back to the autopilot'
        case 'acceptance':
            return choice + ' the result'
        case 'dismiss':
            return 'dismissed ' + (question.match(/^Dismiss (\S+)/)?.[1] ?? 'a finding')
        case 'waive':
            return question.replace(/^Set aside/, 'set aside').replace(/\?$/, '')
        case 'pull.hold':
            return entry.by === 'reel' ? 'kept the ' + request + ' from being merged' : 'asked not to merge the ' + request
        case 'pull.again':
            return 'asked to check the ' + request + ' again'
        case 'pull.merged':
            // Also one that somebody else merged: the record does not say who.
            return 'recorded that the ' + request + ' is merged'
        case 'pull.left':
            return 'left the ' + request + ' open'
        case 'pull.unwatched':
            return 'stopped watching the ' + request
        case 'script.asked':
            return ('had a script run ' + choice).trim()
        case 'script.stop':
            return ('stopped a script ' + choice).trim()
        case 'script.left':
            return ('left a script alone ' + choice).trim()
        case 'class.kept':
            return 'kept the class'
        case 'plan.unchecked':
            return 'went on without a reader of the plan'
    }
    // An answer, and a kind this page does not know: the question and the choice as recorded.
    return question ? 'answered “' + question + '”: ' + choice : (words(entry.kind) + ' ' + choice).trim()
}

/** The reason on one line. One that was not named is said to be missing, but for what the page never asks one for. */
export function why(entry: Intervention): string {
    if (entry.reason) return entry.reason
    if (entry.for) return 'for ' + entry.for.slice(0, 7)
    // Only a pause has Reel hold a merge by itself.
    if (entry.kind === 'pull.hold' && entry.by === 'reel') return 'the run was paused'
    return entry.kind === 'pull.merged' || entry.kind.startsWith('script.') ? '' : 'No reason named'
}
