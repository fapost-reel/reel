import type { Proposal } from './types'

// How an agent's proposal reads.

/** What one button does, named in full. */
export function action(p: Proposal): string {
    switch (p.kind) {
        case 'cancel_run':
            return 'Cancel the run of ' + p.task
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
