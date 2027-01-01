import type { ForgeWords } from './forge'
import { day, minutes, words } from './format'
import type { Intervention } from './types'

// How a decision about a run reads: who, what, and why.

/** The question of the pause a conversation asks, apart from a person's own (domain/nodes, talkQuestion). */
const talkQuestion = 'Hold the run while you talk about it?'
/** The question of a record that takes back what a person accepted (domain/nodes, takeBackQuestion). */
const takeBackQuestion = 'Take the acceptance back?'
/** The question of knowledge that is sent back (domain/nodes/leaveout.go). */
const knowledgeBackQuestion = 'Send the knowledge back?'

/** Whether the decision at i is about holding the run for a conversation, or about letting it go after. */
export function talked(entries: Intervention[], i: number): boolean {
    const entry = entries[i]
    if (entry.kind !== 'pause') return false
    if (entry.choice !== 'resume') return entry.question === talkQuestion
    return entries.slice(0, i).reverse().find((e) => e.kind === 'pause' && e.choice !== 'resume')?.question === talkQuestion
}

/** Why a run is sent back, in the words of the list (domain/nodes, BackCause). */
export const causes: Record<string, string> = {
    failed_check: 'A check failed',
    wrong_result: 'The result is wrong',
    missing_part: 'A part is missing',
    other_approach: 'Another approach is wanted',
    unclear_task: 'The task was unclear',
    other: 'Another reason',
}

/** The causes to choose from. At a gate no check has run. */
export const causeChoices = (gate = false) =>
    Object.entries(causes).filter(([value]) => !(gate && value === 'failed_check')).map(([value, name]) => ({ value, name }))

const names: Record<string, string> = { person: 'You', autopilot: 'Autopilot', reel: 'Reel', agent: 'An agent', external_edit: 'The task’s file' }

export const who = (by: string) => names[by] ?? words(by)

export const when = (at: string) => day(at) + ' ' + minutes(Date.parse(at))

/** What an agent proposed, by the kind its event's reason begins with. */
const proposals: Record<string, string> = { answer: 'an answer', cancel_run: 'to cancel the run', send: 'to send the work', merge: 'to merge' }

export function what(entry: Intervention, forge: ForgeWords, talk = false): string {
    const request = forge.request
    const { choice, question } = entry
    switch (entry.kind) {
        case 'pause':
            if (talk) return choice === 'resume' ? 'let the run go on after the conversation' : 'held the run for a conversation'
            return choice === 'resume' ? 'resumed the run' : 'paused the run'
        case 'criterion':
            return question === takeBackQuestion ? 'took back the acceptance of “' + choice + '”' : 'accepted “' + choice + '” as proven'
        case 'agreement':
            return choice === 'confirmed' ? 'confirmed what was agreed' : 'dropped what was agreed'
        case 'stop':
            return 'stopped the stage'
        case 'retry':
            return 'ran the stage again'
        case 'rework':
        case 'repair':
            return question === knowledgeBackQuestion ? 'sent the knowledge back' : 'sent the change back'
        case 'leave_out':
            return 'left ' + choice + ' out of what is sent'
        case 'fresh_base':
            return 'continued the run on a newer commit'
        case 'conflict':
            return 'started a run to resolve the conflict'
        case 'breakage':
            return 'filed ' + choice + ' to mend the red check'
        case 'defect':
            return choice === 'taken_back' ? 'took back the mark of a defect' : 'marked a defect'
        case 'defect_task':
            return 'filed ' + choice + ' to mend a defect'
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
            return choice === 'send_and_merge' ? 'sent the work and said yes to merging it' : 'sent the work'
        case 'wording':
            return choice === 'own' ? 'went back to the text of Reel for the ' + request : 'wrote the text of the ' + request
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
            return (entry.by === 'autopilot' ? 'looked at the ' + request : 'asked to check the ' + request) + ' again'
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
        case 'external.ended':
            return entry.by === 'reel' ? 'saw the ' + request + ' approved, which ended the wait outside' : 'ended the wait outside'
        case 'class.kept':
            return 'kept the class'
        case 'plan.unchecked':
            return 'went on without a reader of the plan'
        case 'proposal.made':
            return 'proposed ' + (proposals[entry.reason.split(':')[0]] ?? 'an action')
        case 'proposal.taken':
            return 'took the proposal'
        case 'proposal.declined':
            return 'dismissed the proposal'
        case 'proposal.refused':
            return 'refused the proposal'
        case 'proposal.replaced':
            return 'replaced the proposal'
    }
    // An answer, and a kind this page does not know: the question and the choice as recorded.
    return question ? 'answered “' + question + '”: ' + choice : (words(entry.kind) + ' ' + choice).trim()
}

/** The reason on one line. One that was not named is said to be missing, but for what the page never asks one for. */
export function why(entry: Intervention, talk = false): string {
    // What was agreed is named by a digest, and a conversation's hold has no reason to give.
    // Nor has Reel's word to resolve a conflict: what it keeps are the two commits.
    if (talk || ['agreement', 'breakage', 'leave_out', 'conflict'].includes(entry.kind) || entry.question === takeBackQuestion) return ''
    // A proposal's event says the kind before the agent's reason, and a replaced one names the newer.
    if (entry.kind.startsWith('proposal.')) {
        if (entry.kind === 'proposal.made') return entry.reason.slice(entry.reason.indexOf(':') + 1).trim()
        return entry.kind === 'proposal.replaced' ? '' : entry.reason
    }
    if (entry.kind === 'fresh_base') return entry.reason.slice(0, 7)
    if (entry.cause) return (causes[entry.cause] ?? words(entry.cause)) + (entry.reason ? ': ' + entry.reason : '')
    if (entry.reason) return entry.reason
    if (entry.for) return 'for ' + entry.for.slice(0, 7)
    // Only a pause has Reel hold a merge by itself.
    if (entry.kind === 'pull.hold' && entry.by === 'reel') return 'the run was paused'
    return ['pull.merged', 'external.ended'].includes(entry.kind) || entry.kind.startsWith('script.') ? '' : 'No reason named'
}
