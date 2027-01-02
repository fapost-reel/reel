import type { IconName } from './components/Icon.vue'
import type { ForgeWords } from './forge'
import { moment, words } from './format'
import { talked, what, who, why } from './history'
import { outsideStatus, type Said } from './status'
import type { Intervention, JournalEvent, Outside, Stage } from './types'

// The journal in plain words: the records of a run, grouped by stage and said as a person reads
// them. The page groups over what it holds, so a part that begins in the middle of a stage still
// names it and tells its time: both come from the route, not from the records.

/** A piece of a sentence; machine text is set in mono. */
export type Part = string | { code: string }

export interface Line {
    key: number
    at: string
    parts: Part[]
    /** How long a command of the checks took, in ms. */
    took?: number
    /** The whole of a text that stands here by its beginning. */
    whole?: Part[]
}

export interface Entry {
    key: string
    seq: number
    at: string
    icon: IconName
    tone: Said['tone']
    parts: Part[]
    /** What is under the headline; `since` has it count up, as a time that passes or a time ago. */
    note: { parts: Part[]; since?: number; ago?: boolean } | null
    /** A time that is over or runs on, "nodata" for work whose time nothing says, none for a moment. */
    took?: { from: number; to: number | null } | 'nodata'
    /** What is folded, counted. */
    folded: string
    lines: Line[]
}

export interface About {
    stages: Stage[]
    outside?: Outside[]
    history: Intervention[]
    /** The folder of the run's tree, cut from the paths the agent names. */
    root: string
    /** How often Reel sends a change back by itself. */
    repairs: number
    forge: ForgeWords
    /** The run resolves a conflict: it sends into a request that is open already. */
    resolves?: boolean
}

export const text = (parts: Part[]) => parts.map((p) => (typeof p === 'string' ? p : p.code)).join('')

/** `head` is said by the headline of its stage, `line` folds under it, `own` is an entry of its own. */
type Place = 'head' | 'line' | 'own'
interface Told {
    parts: Part[]
    icon?: IconName
    tone?: Said['tone']
}
interface Row {
    place: Place
    say: (e: JournalEvent, about: About) => Told
}

const code = (value: string): Part => ({ code: value })
const told = (before: string, reason: string): Part[] => (reason ? [before + ': ', reason] : [before])
const row = (place: Place, say: Row['say']): Row => ({ place, say })
const head = () => row('head', () => ({ parts: [] }))
/** Why the reviews are not read, without the mark of a last reading. */
export const unreadWhy = (reason: string) => reason.replace(/^over: /, '')
const line = (before: string, icon?: IconName, tone?: Said['tone']) => row('line', (e) => ({ parts: told(before, e.reason), icon, tone }))
/** A reason that is a name of Reel's, such as a kind of failure, reads as words; a sentence stays as it is. */
const worded = (place: Place, before: string, icon: IconName, tone: Said['tone']) => row(place, (e) => ({ parts: told(before, words(e.reason)), icon, tone }))
const own = (before: string, icon: IconName = 'pending', tone: Said['tone'] = 'plain') => row('own', (e) => ({ parts: told(before, e.reason), icon, tone }))
/** A record whose reason is nothing a person reads: a name of Reel's, a digest or a number. */
const plain = (place: Place, before: string, icon: IconName = 'pending', tone: Said['tone'] = 'plain') => row(place, () => ({ parts: [before], icon, tone }))

/** A decision reads as the tab of the decisions says it; `entries` finds which one it is. */
const decision = () =>
    row('own', (e) => ({ parts: [who(e.actor) + ' decided: ' + words(e.reason)], icon: 'pending', tone: 'plain' }))

/** What an agent proposed and what came of it, as the tab of the decisions says it. */
const proposal = () =>
    row('own', (e, a) => {
        const entry: Intervention = { at: e.at, by: e.actor, stage: '', kind: e.type, question: '', choice: '', reason: e.reason, for: '' }
        const because = why(entry)
        return { parts: [who(e.actor) + ' ' + what(entry, a.forge) + (because && because !== 'No reason named' ? ': ' + because : '')] }
    })

// A record of a defect says its choice alone; the words of the mark are with the decision.
const defect = () =>
    row('own', (e, a) => {
        const entry: Intervention = { at: e.at, by: e.actor, stage: '', kind: e.type.replace('decision.', ''), question: '', choice: e.reason, reason: '', for: '' }
        return { parts: [who(e.actor) + ' ' + what(entry, a.forge)], icon: 'pending', tone: 'plain' }
    })

// The criteria a verification left to checks of the pull request, as Reel keeps them.
const namedInCI = (reason: string): Part[] => {
    if (!reason) return ['No criterion waits for a check of the pull request']
    let rows: { what: string; check: string }[]
    try {
        rows = JSON.parse(reason)
    } catch {
        return ['Criteria wait for checks of the pull request']
    }
    return rows.flatMap((r, i): Part[] => [(i ? '; ' : 'Waits for CI: ') + r.what + ', check ', code(r.check)])
}

// The criteria a verification could not prove, as Reel keeps them.
const unprovenHere = (reason: string): Part[] => {
    if (!reason) return ['No criterion goes on unproven']
    let rows: { what: string; left: string }[]
    try {
        rows = JSON.parse(reason)
    } catch {
        return ['Some criteria are not proven here']
    }
    return rows.flatMap((r, i): Part[] => [(i ? '; ' : 'Not proven here: ') + r.what + ', which by the agent’s word rests on ', code(r.left)])
}

const leftToCI = (reason: string): Part[] => {
    const [check, ...rest] = reason.split(', packages ')
    return rest.length ? ['Left to CI: ' + check + ', ', code(short(rest.join(' ').split(' ')).join(', '))] : told('Left to CI', reason)
}

const branched = (before: string) =>
    row('line', (e) => {
        const [branch, commit] = e.reason.split(' ')
        return { parts: [before + ' ', code(branch), ...(commit ? [' at ', code(commit.slice(0, 7))] : [])] }
    })

const states: Record<string, string> = { pass: 'passed', fail: 'failed', blocked: 'could not run', incomplete: 'did not finish', skip: 'skipped' }
/** What a line says of a check that failed without the change too: it ran, and the change has nothing to repair there. */
const old = ': blocked (red without the change too: '
/** A line of the checks: what is planned, or how one ended. */
const ended = (reason: string) =>
    reason.startsWith('plan: ')
        ? 'Planned: ' + reason.slice('plan: '.length)
        : reason.replace(old, ': failed, without the change too (').replace(/^([^:\s][^:]*: [^:]+): (pass|fail|blocked|incomplete|skip)\b/, (_, check, state) => check + ': ' + states[state])

const conversation: Record<string, string> = { ended: 'nothing agreed', agreement: 'an agreement written', 'broken off': 'broke off', held: 'ended, the run stays held', 'not started': 'did not start' }

// One row for every kind of record of a run, one key to a line: handlers/runs/kinds_test.go reads them.
const kinds: Record<string, Row> = {
    'run.started': row('own', (e) => ({ parts: [who(e.actor) + ' started the run'], icon: 'ready', tone: 'plain' })),
    'run.running': plain('head', 'The run goes on', 'ready'),
    'run.ready': plain('own', 'The run is ready to go on', 'ready'),
    'run.waiting': own('Waits for you', 'waiting', 'wait'),
    'run.completed': plain('own', 'The run finished', 'completed'),
    'run.failed': worded('own', 'The run failed', 'failed', 'fail'),
    'run.cancelled': plain('own', 'The run was cancelled', 'cancelled', 'quiet'),
    'run.superseded': own('Another run goes on with this work', 'superseded', 'quiet'),
    'run.repair': head(),
    'run.postponed': row('own', (e) => ({ parts: ['The provider cannot be used now: the stage is tried again ' + moment(e.reason)], icon: 'pending', tone: 'plain' })),
    'run.stuck': own('The repairs make no progress', 'failed', 'fail'),
    'run.files': plain('line', 'Reel noted the files of the change'),
    'run.left_out': line('Not given to the tree of the run'),
    'run.programs': line('Goes on with another version of a program than the project asks for'),
    'run.proven': plain('line', 'Reel saw the tests of the change fail without it', 'completed'),
    'run.not_ready': own('The work is not ready', 'failed', 'fail'),
    'run.failure_counted': plain('line', 'Counted as a failure for the autopilot'),
    'run.route_missing': own('No route for the class', 'failed', 'fail'),
    'run.route_unreadable': own('The route cannot be read', 'failed', 'fail'),
    'node.pending': head(),
    'node.created': head(),
    'node.running': head(),
    'node.waiting': head(),
    'node.completed': head(),
    'node.failed': head(),
    'node.cancelled': head(),
    'attempt.scheduled': head(),
    'attempt.running': head(),
    'attempt.completed': head(),
    'attempt.failed': worded('line', 'The attempt failed', 'failed', 'fail'),
    'attempt.cancelled': plain('line', 'The attempt was stopped', 'cancelled'),
    'attempt.unknown': line('Nobody knows how the attempt ended', 'unknown', 'unknown'),
    'attempt.gone': plain('line', 'The process of the attempt is gone'),
    'attempt.returned': plain('line', 'The sending came back without saying how it ended'),
    'sending.seen': plain('line', 'Reel saw the branch of the run'),
    'sending.left': plain('own', 'Reel does not send again by itself: it waits for you', 'waiting', 'wait'),
    'change.kept': plain('line', 'Reel kept the unfinished change'),
    'artifact.published': head(),
    'decision.repair': head(),
    'stage.sent_back': head(),
    'decision.stop': head(),
    'decision.cancel': decision(),
    'decision.pause': decision(),
    'decision.agreement': decision(),
    'decision.criterion': decision(),
    'decision.send': decision(),
    'decision.leave_out': row('own', (e) => ({ parts: [who(e.actor) + ' left ' + e.reason + ' out of what is sent'], icon: 'pending', tone: 'plain' })),
    'decision.wording': decision(),
    'decision.waive': decision(),
    'decision.class': decision(),
    'decision.dismiss': decision(),
    'decision.close': decision(),
    'decision.retry': decision(),
    'decision.answer': decision(),
    'decision.rework': decision(),
    'decision.fresh_base': decision(),
    'decision.conflict': decision(),
    'decision.breakage': decision(),
    'decision.defect': defect(),
    'decision.defect_task': defect(),
    'decision.mode': decision(),
    'decision.return': decision(),
    'decision.acceptance': decision(),
    'decision.gate': decision(),
    'decision.design_check': decision(),
    'decision.merge': decision(),
    'knowledge.given': row('line', (e) => {
        const count = e.reason.split('\n').filter((l) => l.includes('\t')).length
        return { parts: ['Reel gave the agent the knowledge of the project' + (count ? ': ' + count + (count === 1 ? ' document' : ' documents') : '')] }
    }),
    'knowledge.not_given': line('Knowledge that binds the change was not read'),
    'knowledge.settled': line('Reel settled the knowledge'),
    'observation.invalid': line('A number the executor reported was not recorded'),
    'checkout.left': own('In the checkout'),
    'checkout.restored': plain('own', 'Reel put the checkout back as it was'),
    'checks.left': row('line', (e) => ({ parts: leftToCI(e.reason) })),
    'checks.mac_only': row('line', (e) => ({ parts: e.reason ? told('Built for macOS only, not run here', e.reason.split('\n').join('; ')) : ['No test for macOS alone is left unrun'] })),
    'checks.named': row('line', (e) => ({ parts: namedInCI(e.reason) })),
    'checks.unproven': row('line', (e) => ({ parts: unprovenHere(e.reason) })),
    'checks.ran': row('line', (e) => {
        const [much, ...profiles] = e.reason.split(' ')
        return { parts: [much === 'all' ? 'Reel ran all the checks itself' : much === 'none' ? 'Reel ran no check itself' : told('Reel ran a part of the checks itself, not those of', profiles.join(', ')).join('')] }
    }),
    'proposal.open': plain('own', 'A proposal waits for your word'),
    'proposal.made': proposal(),
    'proposal.taken': proposal(),
    'proposal.declined': proposal(),
    'proposal.refused': proposal(),
    'proposal.replaced': proposal(),
    'class.kept': own('The class stays'),
    'plan.unchecked': own('The plan went on without a reader'),
    'gate.opened': plain('line', 'Reel asked for a yes to the design', 'waiting'),
    'task.gate_written': plain('line', 'Reel wrote the decision into the files of the task'),
    'task.gate_not_written': line('The decision is not in the files of the task', 'failed', 'fail'),
    'task.review_written': plain('line', 'Reel wrote the review into the files of the task'),
    'task.review_not_written': line('The review is not in the files of the task', 'failed', 'fail'),
    'task.class_written': line('Reel wrote the class into the task'),
    'task.class_not_written': line('The class is not in the files of the task', 'failed', 'fail'),
    'task.ready': plain('line', 'The task is ready', 'ready'),
    'task.not_ready': own('The task is not ready', 'failed', 'fail'),
    'task.reopened': own('The task was opened again'),
    'task.to_close': plain('line', 'Reel is to close the task'),
    'task.closed': plain('own', 'The task is closed', 'completed'),
    'task.left_open': own('The task stays open'),
    'conflict.edit_lost': own('An edit does not stand in the resolved conflict', 'failed', 'fail'),
    'conflict.judged': own('The reader judged an edit in doubt'),
    'conflict.asked': own('The reader of the resolution asks a question'),
    'finding.left_out': line('Findings left out'),
    'finding.line_ignored': line('A line of the report was not read as a finding'),
    'notice.ended': row('line', (e) => {
        const [channel, state] = e.reason.split(' ')
        return { parts: ['A message to you' + (channel === 'telegram' ? ' on Telegram' : channel === 'mac' ? ' on this Mac' : '') + (state ? ': ' + state : '')] }
    }),
    'external.waiting': row('own', (e) => ({ parts: ['Waiting outside: ' + e.reason], icon: 'waiting', tone: 'plain' })),
    'card.found': row('own', (e) => ({ parts: [e.reason] })),
    'card.moving': row('line', (e) => ({ parts: [e.reason] })),
    'card.moved': row('own', (e) => ({ parts: [e.reason], icon: 'completed', tone: 'plain' })),
    'card.failed': row('own', (e) => ({ parts: [e.reason], icon: 'failed', tone: 'fail' })),
    'card.asks': row('own', (e) => ({ parts: [e.reason], icon: 'waiting', tone: 'wait' })),
    'card.answered': row('own', (e) => ({ parts: [e.reason] })),
    'card.unread': row('own', (e) => ({ parts: [e.reason], icon: 'unknown', tone: 'unknown' })),
    'channel.asks': row('own', (e) => ({ parts: ['Asked about the ' + e.reason], icon: 'waiting', tone: 'wait' })),
    'channel.skipped': row('own', (e) => ({ parts: ['Not sent, as was said: the ' + e.reason] })),
    'channel.sending': row('line', (e) => ({ parts: ['Sending the ' + e.reason] })),
    'channel.sent': row('own', (e) => ({ parts: ['Sent the ' + e.reason], icon: 'completed', tone: 'plain' })),
    'channel.failed': row('own', (e) => ({ parts: ['Could not send the ' + e.reason], icon: 'failed', tone: 'fail' })),
    'channel.unknown': row('own', (e) => ({ parts: ['Nobody knows whether this arrived: the ' + e.reason], icon: 'unknown', tone: 'unknown' })),
    'channel.heard': row('own', (e) => ({ parts: [e.reason ? 'The team answered in its channel: ' + e.reason : 'The thread of the request was read, with nothing new'] })),
    'channel.unread': row('own', (e) => e.reason
        ? { parts: ['The channel of the team: ' + e.reason], icon: 'unknown', tone: 'unknown' }
        : { parts: ['The message to the team that was not asked about is no longer due'] }),
    'external.ended': row('own', (e) => ({ parts: ['The wait outside ended: ' + e.reason], icon: 'completed', tone: 'plain' })),
    'merge.unchecked': row('own', (e) => ({ parts: told('To be merged without these having run here', e.reason), icon: 'pending' })),
    'pull.unasked': row('own', (_, a) => ({ parts: ['Reel took back its question about merging the ' + a.forge.request], icon: 'ready' })),
    'pull.checks': row('own', (e, a) => ({ parts: told('The checks of the ' + a.forge.request, e.reason), icon: 'pending' })),
    'pull.opened': row('own', (e, a) => ({ parts: [(a.resolves ? 'Reel sent the resolution into the ' : 'Reel opened the ') + a.forge.request, ...(e.reason ? [': ', code(e.reason)] : [])], icon: 'link' })),
    'pull.reviews': row('own', (_, a) => ({ parts: ['Reel read the reviews of the ' + a.forge.request], icon: 'ready' })),
    'pull.reviews_unread': row('own', (e, a) => ({ parts: told('The reviews of the ' + a.forge.request + ' cannot be read', unreadWhy(e.reason)), icon: 'unknown' })),
    'pull.ready': row('own', (_, a) => ({ parts: ['The ' + a.forge.request + ' is ready to merge'], icon: 'ready' })),
    'pull.hold': row('own', (e, a) => ({ parts: told('The ' + a.forge.request + ' is held from merging', e.reason), icon: 'paused' })),
    'pull.left': row('own', (e, a) => ({ parts: told('The ' + a.forge.request + ' was left open', e.reason), icon: 'pending' })),
    'pull.merged': row('own', (_, a) => ({ parts: ['The ' + a.forge.request + ' is merged'], icon: 'completed' })),
    'pull.unwatched': row('own', (e, a) => ({ parts: told('Reel stopped watching the ' + a.forge.request, e.reason), icon: 'pending' })),
    'pull.again': row('own', (e, a) => ({ parts: [e.actor === 'autopilot' ? 'Reel looks at the ' + a.forge.request + ' again by itself' : 'Reel was asked to check the ' + a.forge.request + ' again'], icon: 'pending' })),
    'pull.looks': own('Reel is to look at it again by itself'),
    'pull.update': row('own', (_, a) => ({ parts: ['Reel brought the branch of the ' + a.forge.request + ' up to date'], icon: 'ready' })),
    'script.planned': own('A script is to run after the merge'),
    'script.asked': own('A script was asked for'),
    'script.held': own('A script was held back'),
    'script.started': own('A script started'),
    'script.stop': own('A script was asked to stop'),
    'script.ended': own('A script ended'),
    'script.left': own('A script was left alone'),
    'talk.started': plain('own', 'A conversation began'),
    'talk.drafted': plain('own', 'A conversation ended: an agreement written'),
    'talk.ended': row('own', (e) => {
        const how = e.reason.split(' ').slice(1).join(' ')
        return { parts: told('A conversation ended', conversation[how] ?? how), icon: 'pending' }
    }),
    'executor.tree': head(),
    'executor.started': line('The agent started'),
    'executor.tool': row('line', (e, a) => ({ parts: tool(e.reason, a.root).parts })),
    'executor.check': row('line', (e, a) => ({ parts: ['Ran ', code(clean(e.reason, a.root))] })),
    'executor.checks': row('line', (e) => ({ parts: [ended(e.reason)] })),
    'executor.hooks': line('A script of the project said'),
    'executor.state': line('Note'),
    'executor.retry': line('The provider asked to try again'),
    'executor.permission': line('The agent was not allowed'),
    'executor.limit': line('A limit of the provider'),
    'executor.text': line('The agent said'),
    'executor.left_out': line('Left out of what was sent'),
    'executor.network': line('Kept from the network'),
    'executor.branched': branched('Made the branch'),
    'executor.pushed': branched('Pushed the branch'),
    'executor.titled': line('The title of what is sent'),
    'executor.pull_request': row('line', (e, a) => ({ parts: [a.forge.Request + ': ', code(e.reason)], icon: 'link' })),
}

export const kindNames = Object.keys(kinds)

const unknown: Row = plain('own', 'A record this page has no words for. Raw shows it.', 'unknown', 'unknown')

// Paths.

const stateFile = /(?:\/(?:Application Support|[^/\s'"]+))+\/state\/[0-9a-f-]+\/(?:in|out)\/([\w.-]+)/g
/** A command that begins by going into that folder reads without it; unfolded it is whole. */
const stateFolder = /^cd (["']?)(?:\/(?:Application Support|[^/\s'"]+))+\/state\/[0-9a-f-]+(?:\/(?:in|out))?\1 ?(?:&&|;) */
/** A file of the run's own folder is named by what it holds: "the brief". */
const named = (file: string) => 'the ' + file.replace(/^\d+-/, '').replace(/\.\w+$/, '').replace(/[-_]/g, ' ')

const escaped = (value: string) => value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

function clean(value: string, root: string): string {
    const out = value.replace(stateFolder, '').replace(stateFile, (_, file) => named(file))
    if (!root) return out
    return out.replace(new RegExp('^cd ["\']?' + escaped(root) + '[^&;]*(?:&&|;)\\s*'), '').replaceAll(root + '/', '')
}

const verbs: Record<string, string> = { Read: 'Read', Write: 'Wrote', Edit: 'Edited', Grep: 'Searched for', Glob: 'Listed', Bash: 'Ran' }

function tool(reason: string, root: string): { parts: Part[] } {
    const space = reason.indexOf(' ')
    const name = space < 0 ? reason : reason.slice(0, space)
    const rest = clean(space < 0 ? '' : reason.slice(space + 1), root)
    const verb = verbs[name]
    if (!verb) return { parts: ['Used ' + name + (rest ? ' ' : ''), ...(rest ? [code(rest)] : [])] }
    // A file of the run is said in words, so not as machine text.
    if (rest.startsWith('the ') && reason.includes('/state/')) return { parts: [verb + ' ' + rest] }
    return { parts: rest ? [verb + ' ', code(rest)] : [verb] }
}

/** A package reads without the host and the repository it is of. */
const short = (names: string[]) => names.map((n) => n.replace(/^[\w-]+\.[a-z]+\/[\w.-]+\/[\w.-]+\//, ''))

/** How much of a text stands before it is unfolded. */
const shown = 120

function lineOf(e: JournalEvent, said: Told, about: About): Line {
    let whole = said.parts
    // The command with its folder, where the line leaves it out.
    if (e.type === 'executor.tool' && about.root && e.reason.startsWith('Bash cd ')) whole = ['Ran ', code(e.reason.slice(5))]
    if (e.reason.endsWith('…')) whole = [...whole, ' (Reel kept only the beginning.)']
    let left = shown
    const cut: Part[] = []
    for (const part of said.parts) {
        const value = typeof part === 'string' ? part : part.code
        if (value.length <= left) cut.push(part)
        else {
            const begin = value.slice(0, left) + '…'
            cut.push(typeof part === 'string' ? begin : code(begin))
            break
        }
        left -= value.length
    }
    return { key: e.seq, at: e.at, parts: cut, whole: text(cut) === text(whole) ? undefined : whole }
}

// Stages.

interface Group {
    node: string
    events: JournalEvent[]
    lines: JournalEvent[]
}

/** A result of a check, "<profile>: <check>: <state>". */
const result = (reason: string) => /^([^:\s][^:]*: [^:]+): (pass|fail|blocked|incomplete|skip|left)\b/.exec(reason)
/** A line of the checks that shows the command before it is over. */
const ends = (e: JournalEvent) =>
    ['executor.check', 'executor.started', 'executor.tool', 'attempt.completed', 'attempt.failed', 'attempt.cancelled', 'attempt.unknown'].includes(e.type) ||
    (e.type === 'executor.checks' && !/^(plan: |waiting for )/.test(e.reason))

/** Who did it, inside a sentence. An agent's act is never told as the person's. */
const by = (actor: string) => who(actor).replace(/^(You|An)\b/, (word) => word.toLowerCase())

const waits: Record<string, (stage: string) => string> = {
    question: (s) => s + ' asked a question',
    circling: (s) => s + ' asked questions for the third time',
    class: () => 'the class of the task needs your word',
    attempts: (s) => 'no attempt is left at ' + s,
    unknown: (s) => 'nobody knows how the last attempt of ' + s + ' ended',
    access: (s) => 'the executor of ' + s + ' cannot be reached as it is set up',
    verification: () => 'the verification did not pass',
    review: () => 'the review found what blocks the work',
    send: () => 'the work is to be sent',
    gate: () => 'the design needs your yes',
    hooks: () => 'a script of the project refused',
    stopped: (s) => s + ' was stopped',
    discussed: () => 'a conversation',
}

export function entries(events: JournalEvent[], about: About): Entry[] {
    const list = [...events].sort((a, b) => a.seq - b.seq)
    const stageOf = new Map<string, { name: string; round: number; node: Stage['nodes'][number] }>()
    for (const stage of about.stages) stage.nodes.forEach((node, i) => stageOf.set(node.id, { name: stage.name, round: i + 1, node }))
    const nameOf = (node: string) => stageOf.get(node)?.name ?? 'a stage'

    const cancel = list.filter((e) => ['decision.cancel', 'run.cancelled', 'checkout.left', 'checkout.restored'].includes(e.type))
    const cancelled = cancel.some((e) => e.type === 'decision.cancel' || e.type === 'run.cancelled')

    // Each decision of the history is said once, also where several share a kind and a moment.
    const taken = new Set<number>()
    const decided = (e: JournalEvent) => {
        const kind = e.type.slice('decision.'.length)
        const same = about.history
            .map((entry, i) => ({ entry, i }))
            .filter(({ entry, i }) => !taken.has(i) && entry.kind === kind && Date.parse(entry.at) === Date.parse(e.at))
        const found = same.find(({ entry }) => entry.choice === e.reason) ?? same[0]
        if (found) taken.add(found.i)
        return found
    }

    const groups = new Map<string, Group>()
    const owns: Entry[] = []
    /** The stage that last began work, where a record of the run alone belongs. */
    let latest = ''
    /** Who stopped which stage. */
    let stopped = ''

    const group = (node: string) => {
        let g = groups.get(node)
        if (!g) groups.set(node, (g = { node, events: [], lines: [] }))
        return g
    }
    const moment = (e: JournalEvent, said: Told, more: Partial<Entry> = {}): Entry => ({
        key: 's:' + e.seq, seq: e.seq, at: e.at, icon: said.icon ?? 'pending', tone: said.tone ?? 'plain', parts: said.parts, note: null, folded: '', lines: [], ...more,
    })

    for (const [i, e] of list.entries()) {
        const kind = kinds[e.type] ?? unknown
        // Any record of a stage tells which one is under way: its beginning may not be held.
        if (e.node) latest = e.node
        if (e.type === 'decision.stop') stopped = by(e.actor) + ' stopped ' + nameOf(e.node)
        if (cancelled && cancel.includes(e)) continue
        if (kind.place !== 'own') {
            const node = e.node || (kind.place === 'line' ? latest : '')
            if (node) {
                const g = group(node)
                g.events.push(e)
                if (kind.place === 'line') g.lines.push(e)
            } else if (kind.place === 'line') owns.push(moment(e, kind.say(e, about), { lines: [] }))
            continue
        }
        let said = kind.say(e, about)
        if (e.type.startsWith('decision.')) {
            const found = decided(e)
            if (found) {
                const talk = talked(about.history, found.i)
                const because = why(found.entry, talk)
                said = { ...said, parts: [who(found.entry.by) + ' ' + what(found.entry, about.forge, talk) + (because && because !== 'No reason named' ? ': ' + because : '')] }
            }
            owns.push(moment(e, said))
        } else if (e.type === 'run.waiting') {
            const over = list.slice(i + 1).find((x) => /^run\.(running|ready|waiting|completed|failed|cancelled|superseded)$/.test(x.type) || x.type === 'decision.cancel')
            const paused = e.reason === 'paused'
            const because = (e.reason === 'stopped' && stopped) || (waits[e.reason]?.(nameOf(latest)) ?? e.reason)
            const from = Date.parse(e.at)
            const parts: Part[] = paused
                ? [over ? 'Was paused' : 'Paused']
                : [(over ? 'Waited for you' : 'Waits for you') + (e.reason === 'stopped' ? ', because ' + because : ': ' + because)]
            owns.push(moment(e, { parts }, {
                icon: paused ? 'paused' : over ? 'completed' : 'waiting',
                tone: paused || over ? 'plain' : 'wait',
                took: { from, to: over ? Math.max(from, Date.parse(over.at)) : null },
            }))
        } else if (e.type === 'external.waiting') {
            const over = list.slice(i + 1).find((x) => x.type === 'external.ended' && x.reason === e.reason)
            const stage = about.outside?.find((s) => s.name === e.reason)
            const tone = stage && !over ? outsideStatus(stage).tone : 'plain'
            owns.push(moment(e, { ...said, tone }))
        } else owns.push(moment(e, said))
    }

    if (cancelled) {
        const end = cancel.find((e) => e.type === 'decision.cancel') ?? cancel.find((e) => e.type === 'run.cancelled')!
        const found = end.type === 'decision.cancel' ? decided(end) : undefined
        const left = cancel.filter((e) => e.type.startsWith('checkout.'))
        const note = [
            ...(found?.entry.reason ? [found.entry.reason] : []),
            ...left.map((e) => (e.type === 'checkout.restored' ? 'The checkout was put back as it was.' : 'In the checkout: ' + e.reason)),
        ].join('. ')
        owns.push({ ...moment(end, { parts: [who(end.actor) + ' cancelled the run'], icon: 'cancelled', tone: 'quiet' }), key: 's:' + cancel[0].seq, note: note ? { parts: [note] } : null })
    }

    for (const g of groups.values()) owns.push(stageEntry(g, about, stageOf.get(g.node), decided))
    return owns.sort((a, b) => b.seq - a.seq)
}

const made: Record<string, string> = { specification: 'the agent wrote the specification', change: 'the agent changed the code', pull_request: 'Reel sent the work', refusal: 'a script of the project refused' }

function stageEntry(
    g: Group,
    about: About,
    stage: { name: string; round: number; node: Stage['nodes'][number] } | undefined,
    decided: (e: JournalEvent) => { entry: Intervention; i: number } | undefined,
): Entry {
    const all = (type: string) => g.events.filter((e) => e.type === type)
    const last = (type: string) => all(type).at(-1)
    const anchor = last('attempt.scheduled') ?? g.events[0]
    const status = stage?.node.status ?? (last('node.failed') ? 'failed' : last('node.cancelled') ? 'cancelled' : last('node.completed') ? 'completed' : 'running')
    const name = (stage?.name ?? 'a stage') + (stage && stage.round > 1 ? ', round ' + stage.round : '')

    const results = all('executor.checks').map((e) => result(e.reason)).filter((r) => r !== null)
    // What a person gave the step, as an accepted criterion or an agreement, is no work of the stage.
    const published = all('artifact.published').filter((e) => e.actor !== 'person').at(-1)
    const red = results.filter((r) => r[2] === 'fail')
    const blocked = results.filter((r) => r[2] === 'blocked')

    let icon: IconName = 'completed'
    let tone: Said['tone'] = 'plain'
    const parts: Part[] = [name + ': ']
    const fail = (failed: Part[]) => {
        icon = 'check_failed'
        tone = 'fail'
        parts.push(...failed)
    }
    if (status === 'cancelled') {
        icon = 'cancelled'
        const stop = last('decision.stop')
        parts.push(stop ? 'stopped by ' + by(stop.actor) : 'cancelled')
    } else if (status === 'failed') {
        const reason = last('attempt.failed')?.reason || last('node.failed')?.reason || ''
        icon = 'failed'
        tone = 'fail'
        parts.push('failed' + (reason ? ': ' + words(reason) : ''))
    } else if (status === 'pending') {
        // Its turn may wait for the person, as the sending does for a yes.
        icon = 'pending'
        tone = 'quiet'
        parts.push('not started')
    } else if (status === 'paused') {
        icon = 'paused'
        parts.push('paused')
    } else if (status === 'running') {
        icon = 'running'
        tone = 'run'
        parts.push('running')
    } else if (status === 'waiting') {
        icon = 'waiting'
        parts.push('waiting')
    } else if (published?.reason === 'verification') {
        // As the verification says it: a guess from the lines of the checks would call a refusal a pass.
        const { result: work, checks, failed = [], more, waits = [] } = published
        const names = (of: RegExpExecArray[]): Part[] => (of.length ? [': ', code(of.map((r) => r[1]).join(', '))] : [])
        if (!work) {
            icon = 'unknown'
            tone = 'unknown'
            parts.push('ended, and its report cannot be read')
        } else if (checks === 'failed') fail(['checks failed', ...(failed.length ? [': ', code(short(failed).join(', ')), more ? ' and others' : ''] : names(red))])
        else if (checks === 'blocked') {
            const [was, refused] = [blocked.filter((r) => r.input.includes(old)), blocked.filter((r) => !r.input.includes(old))]
            fail([
                ...(refused.length || !was.length ? ['checks could not run', ...names(refused)] : []),
                ...(was.length ? [(refused.length ? '; ' : '') + 'checks failed, without the change too', ...names(was)] : []),
            ])
        }
        else if (work === 'unproven' && waits.length) parts.push('waits for the ' + (waits.length > 1 ? 'checks ' : 'check '), code(waits.join(', ')), ' of the pull request')
        else if (work === 'unproven') {
            icon = 'unknown'
            tone = 'unknown'
            parts.push('not proven here')
        }
        else if (work === 'failed') fail([(checks === 'passed' ? 'the checks passed, but ' : '') + 'the agent found the work not done'])
        else parts.push(checks === 'passed' ? 'checks passed' : 'passed, though no check of Reel passed')
    }
    else if (stage?.node.carried) parts.push('the change was taken from the run before')
    else if (published) parts.push(made[published.reason] ?? 'the agent wrote the ' + about.forge.kind(published.reason))
    else parts.push('done')

    for (const e of all('decision.repair')) {
        const at = Date.parse(e.at)
        const found = decided(e)
        // As the engine counts: since a person sent the change back.
        let n = 0
        for (const entry of about.history) {
            if (Date.parse(entry.at) > at) break
            if (entry.kind === 'rework' && entry.by === 'person') n = 0
            else if (entry.kind === 'repair') n++
        }
        const question = found?.entry.question ?? ''
        const cause = question.startsWith('The review')
            ? 'the review found ' + found!.entry.reason
            : question.startsWith('A script')
              ? 'a script of the project refused'
              : question && !question.startsWith('The verification')
                ? 'knowledge that binds the change was not read'
                : ''
        if (cause && text(parts).startsWith(name + ': the agent wrote the review')) parts.splice(1, parts.length - 1, cause)
        else if (cause) parts.push('. ' + cause[0].toUpperCase() + cause.slice(1))
        parts.push('. The agent repairs it' + (n ? ', ' + n + ' of ' + about.repairs : ''))
        if (tone === 'plain') {
            icon = 'check_failed'
            tone = 'fail'
        }
    }
    const attempts = Math.max(stage?.node.attempts.length ?? 0, all('attempt.scheduled').length)
    if (attempts > 1) parts.push(', ' + attempts + ' attempts')

    // What goes on now, of a stage that runs.
    let note: Entry['note'] = null
    if (status === 'running') {
        const checks = [...g.events].reverse()
        const current = checks.findIndex((e) => e.type === 'executor.check')
        const check = current >= 0 && !checks.slice(0, current).some(ends) ? checks[current] : undefined
        const activity = checks.find((e) => e.type === 'executor.tool' || e.type === 'executor.checks' || e.type === 'executor.started')
        if (check) note = { parts: ['Now: ', code(clean(check.reason, about.root))], since: Date.parse(check.at) }
        else if (activity?.type === 'executor.tool') note = { parts: ['Last: ', ...tool(activity.reason, about.root).parts], since: Date.parse(activity.at), ago: true }
        else if (activity?.reason.startsWith('waiting for ')) note = { parts: [activity.reason] }
        else if (activity?.type === 'executor.checks' && !results.length) {
            const planned = all('executor.checks').flatMap((e) => /^plan: (.*?: .*?): /.exec(e.reason)?.[1] ?? [])
            if (planned.length) note = { parts: ['Checks are running: ', code(planned.join(', '))] }
        }
    }

    // A command ran until something shows it over.
    const lines = g.lines.map((e) => {
        const out = lineOf(e, (kinds[e.type] ?? unknown).say(e, about), about)
        if (e.type === 'executor.check') {
            const next = g.events.find((x) => x.seq > e.seq && ends(x))
            if (next) out.took = Math.max(0, Date.parse(next.at) - Date.parse(e.at))
            else if (status === 'running') out.parts[0] = 'Running '
        }
        return out
    })

    const count = (n: number, one: string) => (n ? n + ' ' + one + (n === 1 ? '' : 's') : '')
    const folded = [count(all('executor.tool').length, 'action'), count(results.length, 'check')].filter(Boolean).join(', ') || count(lines.length, 'record')

    return { key: 'n:' + g.node, seq: anchor.seq, at: anchor.at, icon, tone, parts, note, took: timeOf(g, stage?.node), folded, lines }
}

function timeOf(g: Group, node: Stage['nodes'][number] | undefined): Entry['took'] {
    const spans = (node?.attempts ?? []).flatMap((a) => (a.span ? [a.span] : []))
    if (spans.length) {
        const from = Math.min(...spans.map((s) => Date.parse(s.from)))
        if (spans.some((s) => s.open)) return { from, to: null }
        return { from, to: Math.max(from, ...spans.map((s) => Date.parse(s.to))) }
    }
    // Nothing ran, so no time is missing.
    if (!g.events.some((e) => e.attempt)) return undefined
    const at = g.events.map((e) => Date.parse(e.at))
    const [from, to] = [Math.min(...at), Math.max(...at)]
    return to > from ? { from, to } : 'nodata'
}
