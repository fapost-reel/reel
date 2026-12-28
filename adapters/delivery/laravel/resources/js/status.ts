// The three kinds of status, each with its own shapes and words. Green is only for what a
// checker passed and a person accepted, teal only for what runs.
import type { IconName } from './components/Icon.vue'
import type { Outside } from './types'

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
    paused: said('paused', 'Paused', 'quiet'),
    cancelled: said('cancelled', 'Cancelled', 'quiet'),
    superseded: said('superseded', 'Superseded', 'quiet'),
}
export const execution = (status: string) => executions[status] ?? said('unknown', status, 'unknown')

/** A stage outside Reel is in the colour of waiting while it is the person's word that ends it. */
export function outsideStatus({ span, signal, stuck }: Outside): Said {
    if (!span) return execution('pending')
    return span.open ? said('waiting', 'Waiting outside', signal === 'person' || stuck ? 'wait' : 'plain') : execution('completed')
}

/** A run waits for the person; a node only waits. */
export const runExecution = (status: string, need = '') => {
    // A paused run waits for nothing of the person, so it is not said in the colour of waiting.
    if (status === 'waiting' && need === 'paused') return execution('paused')
    return status === 'waiting' ? said('waiting', 'Waiting for you', 'wait') : execution(status)
}

/** The word of a run in the list whose card asks for the person; the run itself goes on. */
export const cardAsks = said('waiting', 'card waits for you', 'wait')
/** That of a run with a message to the team. */
export const messageAsks = said('waiting', 'message waits for you', 'wait')

/** Who asked, when and why, on one line; a reason that was not named is said to be missing. */
export const saidBy = (word: { by: string; client?: string; why: string }, at: string) =>
    asked(word) + ', ' + at + ': ' + (word.why || 'no reason named')

/** Who a word on a run is of: "You", "Reel", or the agent with the program of its conversation. */
export const asked = (word: { by: string; client?: string } | null | undefined) => {
    if (word?.by === 'reel') return 'Reel'
    if (word?.by === 'agent') return 'An agent' + (word.client ? ' in ' + word.client : '')
    return 'You'
}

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

const findings: Record<string, Said> = {
    open: said('pending', 'Open', 'plain'),
    fixed: said('ready', 'Fixed', 'plain'),
    closed: said('completed', 'Closed', 'plain'),
    deferred: said('superseded', 'Deferred', 'quiet'),
    dismissed: said('cancelled', 'Dismissed', 'quiet'),
}
/** How a finding of review stands. One that the run waits on has the mark and colour of waiting. */
export function finding(status: string, waits: boolean): Said {
    const out = findings[status] ?? said('unknown', status, 'unknown')
    return waits ? said('waiting', out.label, 'wait') : out
}
