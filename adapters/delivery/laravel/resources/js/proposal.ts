import { words } from './format'
import type { Proposal } from './types'

// How an agent's proposal reads.

/** What one button does, named in full. */
export function action(p: Proposal): string {
    switch (p.kind) {
        case 'cancel_run':
            return 'Cancel run ' + p.run + ' of ' + p.task
        case 'close_task':
            return 'Take ' + p.task + ' out of the queue'
        case 'autopilot':
            return 'Turn the autopilot on — ' + (p.position === 'free' ? 'without stops' : 'with stops')
        case 'merge':
            return 'Merge'
        case 'spec_edit':
            return 'Send as one pull request'
    }
    return 'Send'
}

/** What was proposed, for the list of those decided. */
export function proposed(p: Pick<Proposal, 'kind' | 'task' | 'position' | 'spec'>): string {
    switch (p.kind) {
        case 'answer':
            return 'An answer for ' + p.task
        case 'cancel_run':
            return 'Cancelling a run of ' + p.task
        case 'send':
            return 'Sending the work of ' + p.task
        case 'merge':
            return 'Merging ' + p.task
        case 'close_task':
            return 'Taking ' + p.task + ' out of the queue'
        case 'autopilot':
            return 'Turning the autopilot on ' + (p.position === 'free' ? 'without stops' : 'with stops')
        case 'spec_edit':
            return 'An edit of the specification ' + (p.spec?.id ?? '')
    }
    return words(p.kind)
}

/** How a settled one ended. */
export function ended(p: Proposal): string {
    if (p.state === 'taken') return 'taken by you' + (p.outcome === 'edited' ? ', edited' : '')
    if (p.state === 'declined') return 'dismissed by you'
    if (p.state === 'refused') return 'refused by Reel: ' + p.outcome
    return 'replaced by a newer one'
}
