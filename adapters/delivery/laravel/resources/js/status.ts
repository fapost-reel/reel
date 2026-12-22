// The three kinds of status, each with its own shapes and words. Green is only for what a
// checker passed and a person accepted, teal only for what runs.
import type { IconName } from './components/Icon.vue'

export interface Said {
    icon: IconName
    label: string
    tone: 'quiet' | 'plain' | 'run' | 'wait' | 'fail' | 'ok' | 'unknown'
}

const said = (icon: IconName, label: string, tone: Said['tone']): Said => ({ icon, label, tone })

const executions: Record<string, Said> = {
    pending: said('pending', 'Pending', 'quiet'),
    ready: said('ready', 'Ready', 'plain'),
    running: said('running', 'Running', 'run'),
    waiting: said('waiting', 'Waiting', 'wait'),
    completed: said('completed', 'Completed', 'plain'),
    failed: said('failed', 'Failed', 'fail'),
    unknown: said('unknown', 'Unknown', 'unknown'),
    cancelled: said('cancelled', 'Cancelled', 'quiet'),
    superseded: said('superseded', 'Superseded', 'quiet'),
}
export const execution = (status: string) => executions[status] ?? said('unknown', status, 'unknown')

/** A run waits for the person; a node only waits. */
export const runExecution = (status: string) =>
    status === 'waiting' ? said('waiting', 'Waiting for you', 'wait') : execution(status)

export function evaluation(value: string): Said {
    if (value === 'passed') return said('passed', 'Checker passed', 'ok')
    if (value === 'failed') return said('check_failed', 'Checker failed', 'fail')
    return said('not_verified', 'Not verified', 'quiet')
}

export function acceptance(value: string): Said {
    if (value === 'accepted') return said('accepted', 'Accepted', 'ok')
    if (value === 'rejected') return said('rejected', 'Rejected', 'fail')
    return said('not_accepted', 'Not accepted yet', 'quiet')
}
