import { describe, expect, it } from 'vitest'
import { forgeWords } from './forge'
import { duration } from './format'
import { entries, kindNames, text, type About, type Entry } from './journal'
import records from './testdata/journal.json'
import type { Intervention, JournalEvent, Stage } from './types'

const red = 'github.com/fapost-reel/reel/adapters/secrets/keychain'
type Recorded = { root: string; stages: Stage[]; history: Intervention[]; events: JournalEvent[] }
// What the two runs recorded, with what the page is told of a red verification.
const runs = (records as unknown as Recorded[]).map((run) => ({
    ...run,
    events: run.events.map((e) => (e.type === 'artifact.published' && e.reason === 'verification' ? { ...e, result: 'failed' as const, checks: 'failed', failed: [red] } : e)),
}))
const forge = forgeWords()
const about = (run: Partial<Recorded> = {}): About => ({ stages: run.stages ?? [], history: run.history ?? [], root: run.root ?? '/w', repairs: 2, forge })
const read = (run: Recorded, events = run.events) => entries(events, about(run))
const heads = (list: Entry[]) => list.map((e) => text(e.parts))
const took = (e: Entry) => (typeof e.took === 'object' && e.took.to !== null ? duration(e.took.to - e.took.from) : e.took)
const everything = (e: Entry) => [text(e.parts), e.note ? text(e.note.parts) : '', ...e.lines.map((l) => text(l.whole ?? l.parts))].join('\n')

let seq = 0
const event = (type: string, over: Partial<JournalEvent> = {}): JournalEvent => ({
    seq: ++seq, type, actor: 'reel', reason: '', at: new Date(Date.parse('2026-01-01T12:00:00Z') + seq * 1000).toISOString(), node: '', attempt: '', ...over,
})
const stage = (name: string, id: string, status: string): Stage =>
    ({ name, nodes: [{ id, status, attempts: [{ id: 'a' + id, number: 1, status, span: null }] }] }) as unknown as Stage

describe('a line under a stage', () => {
    const lines = (events: JournalEvent[], status: string) => entries(events, about({ stages: [stage('verify', 'l', status)] })).at(-1)!.lines

    it('says how a check ended in words, and what is still running as running', () => {
        const events = [event('executor.check', { node: 'l', reason: 'go vet ./...' }), event('executor.check', { node: 'l', reason: 'go test ./...' })]
        expect(lines(events, 'running').map((l) => text(l.parts))).toEqual(['Ran go vet ./...', 'Running go test ./...'])
        const ended = lines([event('executor.checks', { node: 'l', reason: 'go: tests (go test): fail (go 1)' }), event('executor.checks', { node: 'l', reason: 'plan: go: pass' })], 'completed')
        expect(ended.map((l) => text(l.parts))).toEqual(['go: tests (go test): failed (go 1)', 'Planned: go: pass'])
    })

    it('leaves out the folder of the run a command goes into, and keeps it unfolded', () => {
        const [one] = lines([event('executor.tool', { node: 'l', reason: 'Bash cd "/Users/ada/Library/Application Support/Reel/state/01a2-b/in" && head 1-brief.md' })], 'running')
        expect(text(one.parts)).toBe('Ran head 1-brief.md')
        expect(text(one.whole!)).toContain('/state/01a2-b/in')
    })

    it('says what was kept from the network', () => {
        const [one] = lines([event('executor.network', { node: 'l', reason: 'a command asked for api.anthropic.com, and only the agent itself reaches it' })], 'completed')
        expect(text(one.parts)).toBe('Kept from the network: a command asked for api.anthropic.com, and only the agent itself reaches it')
    })
})

describe('the channel of the team', () => {
    it('is said to have answered only where somebody did', () => {
        const list = entries([event('channel.heard', { reason: 'replies: 1, reactions: 0' }), event('channel.heard')], about())
        expect(heads(list)).toEqual(['The thread of the request was read, with nothing new', 'The team answered in its channel: replies: 1, reactions: 0'])
    })

    it('says that a reason is over, not that there is one', () => {
        const list = entries([event('channel.unread', { reason: 'you are not in this channel' }), event('channel.unread')], about())
        expect(heads(list)).toEqual(['The message to the team that was not asked about is no longer due', 'The channel of the team: you are not in this channel'])
    })
})

describe('the headline of a stage', () => {
    const verify = (over: Partial<JournalEvent>, before: JournalEvent[] = []) =>
        heads(entries([...before, event('artifact.published', { node: 'h', reason: 'verification', ...over })], about({ stages: [stage('verify', 'h', 'completed')] }))).at(-1)

    it('claims a pass only where the verification says one', () => {
        expect(verify({ result: 'passed', checks: 'passed' })).toBe('verify: checks passed')
        expect(verify({ result: 'passed', checks: 'none' })).toBe('verify: passed, though no check of Reel passed')
        expect(verify({ result: 'passed', checks: '' })).toBe('verify: passed, though no check of Reel passed')
        expect(verify({ result: 'failed', checks: 'passed' })).toBe('verify: the checks passed, but the agent found the work not done')
        expect(verify({ result: 'failed', checks: '' })).toBe('verify: the agent found the work not done')
        expect(verify({})).toBe('verify: ended, and its report cannot be read')
    })

    it('does not call failed what could not run', () => {
        const blocked = event('executor.checks', { node: 'h', reason: 'python: tests (pytest): blocked (no module named x)' })
        expect(verify({ result: 'failed', checks: 'blocked', failed: ['tests/x.py::test_it'] }, [blocked])).toBe('verify: checks could not run: python: tests (pytest)')
    })

    it('says of a check red without the change too that it failed, not that it could not run', () => {
        const old = event('executor.checks', { node: 'h', reason: 'go: tests (go test): blocked (red without the change too: x/sub TestA: a_test.go:3: no Node)' })
        const refused = event('executor.checks', { node: 'h', reason: 'go: static (go vet): blocked (refused)' })
        expect(verify({ result: 'failed', checks: 'blocked' }, [old])).toBe('verify: checks failed, without the change too: go: tests (go test)')
        expect(verify({ result: 'failed', checks: 'blocked' }, [old, refused])).toBe(
            'verify: checks could not run: go: static (go vet); checks failed, without the change too: go: tests (go test)',
        )
    })

    it('says who stopped a stage, an agent as an agent', () => {
        const stopped = (actor: string) => heads(entries([event('decision.stop', { node: 'h', actor }), event('run.waiting', { reason: 'stopped' })], about({ stages: [stage('implement', 'h', 'cancelled')] })))
        expect(stopped('agent')).toEqual(['Waits for you, because an agent stopped implement', 'implement: stopped by an agent'])
        expect(stopped('person')).toEqual(['Waits for you, because you stopped implement', 'implement: stopped by you'])
        // The word of who did it may be in a part of the journal that is not held.
        expect(heads(entries([event('run.waiting', { reason: 'stopped' })], about()))).toEqual(['Waits for you, because a stage was stopped'])
    })

    it('says of a stage that nothing of it has begun, or that it is paused', () => {
        const one = (status: string) => entries([event('node.created', { node: 'h', reason: 'ship' })], about({ stages: [stage('ship', 'h', status)] }))[0]
        expect([text(one('pending').parts), one('pending').tone]).toEqual(['ship: not started', 'quiet'])
        expect([text(one('paused').parts), one('paused').icon]).toEqual(['ship: paused', 'paused'])
    })
})

describe('what an agent proposed', () => {
    it('reads as the decisions say it, whatever came of it', () => {
        const list = entries([event('proposal.made', { actor: 'agent', reason: 'merge: the checks are green' }), event('proposal.taken', { actor: 'person', reason: 'as proposed' })], about())
        expect(heads(list)).toEqual(['You took the proposal: as proposed', 'An agent proposed to merge: the checks are green'])
    })
})

describe('the journal of two real runs', () => {
    it('says what was done, why the run did not finish and how long each stage took', () => {
        const list = read(runs[0])
        expect(heads(list)).toEqual([
            'You cancelled the run',
            'Waited for you, because you stopped verify',
            'verify, round 2: stopped by you',
            'implement, round 2: the agent changed the code',
            'verify: checks failed: adapters/secrets/keychain. The agent repairs it, 1 of 2',
            'implement: the agent changed the code',
            'analyze: the agent wrote the specification',
            'You started the run',
        ])
        expect(list.map(took).slice(1, 7)).toEqual(['11m 41s', '1m 12s', '42s', '9m 30s', '3m 44s', '31s'])
        expect(text(list[0].note!.parts)).toContain('domain/jigformat/plan.go, domain/jigformat/plan_test.go')
        expect(list.map((e) => e.tone)).not.toContain('wait')
    })

    it('takes a change of stage as one entry', () => {
        for (const run of runs) {
            const list = read(run)
            const nodes = run.stages.flatMap((s) => s.nodes)
            expect(list.filter((e) => e.key.startsWith('n:'))).toHaveLength(nodes.length)
            expect(new Set(list.map((e) => e.key)).size).toBe(list.length)
        }
        expect(heads(read(runs[1]))[1]).toBe('verify, round 2: cancelled')
    })

    it('names the files of the project from its root, and the folder of the run in words', () => {
        const analyze = read(runs[1]).find((e) => text(e.parts).startsWith('analyze'))!
        const lines = analyze.lines.map((l) => text(l.parts)).join('\n')
        expect(lines).toContain('Read the brief')
        expect(lines).toContain('Read domain/jigformat/plan.go')
        expect(lines).toContain('Wrote the specification')
        expect(lines).not.toContain('Application Support')
        const all = read(runs[0]).map(everything).join('\n')
        expect(all).not.toMatch(/ac4657cf|executor\.|attempt\.|knowledge\.|node\./)
    })

    it('keeps a long command whole when it is unfolded', () => {
        const long = read(runs[0]).flatMap((e) => e.lines).find((l) => l.whole && text(l.whole).includes('head -40'))!
        expect(text(long.parts)).not.toContain('cd /Users')
        expect(text(long.whole!)).toContain('cd /Users/ada/Projects/reel/domain/jigformat &&')
    })

    // A part of 200 records may begin anywhere in a stage.
    it('keeps the names and the durations of a stage whose beginning is not held', () => {
        const list = read(runs[0], runs[0].events.filter((e) => e.seq >= 72))
        const verify = list.find((e) => e.key === 'n:n3')!
        expect(text(verify.parts)).toMatch(/^verify: checks failed/)
        expect(took(verify)).toBe('9m 30s')
        expect(list.map(took)).not.toContain('<1s')
    })

    it('says no data for a stage that worked and has no time, never zero', () => {
        const list = entries([event('executor.tool', { node: 'x', attempt: 'ax', reason: 'Read /w/a.go' })], about({ stages: [stage('analyze', 'x', 'completed')] }))
        expect(list[0].took).toBe('nodata')
    })
})

describe('what goes on now', () => {
    const stages = [stage('verify', 'v', 'running')]
    const at = { node: 'v', attempt: 'av' }
    const now = (...events: JournalEvent[]) => {
        const note = entries([event('attempt.scheduled', at), ...events], about({ stages }))[0].note
        return note ? text(note.parts) : ''
    }
    const check = () => event('executor.check', { ...at, reason: 'go test ./...' })

    it('is the command of the checks that started last, until something shows it ended', () => {
        expect(now(check())).toBe('Now: go test ./...')
        expect(now(check(), event('executor.checks', { ...at, reason: 'plan: go: tests: full' }))).toBe('Now: go test ./...')
        for (const [type, reason] of [['executor.checks', 'go: tests (go test): pass'], ['executor.started', 'sonnet'], ['executor.tool', 'Read /w/a.go']]) {
            // In this order: a record made before the check would stand before it.
            const started = check()
            expect(now(started, event(type, { ...at, reason }))).not.toContain('Now:')
        }
        expect(now(check(), event('executor.tool', { ...at, reason: 'Read /w/a.go' }))).toBe('Last: Read a.go')
        expect(now(event('executor.checks', { ...at, reason: 'waiting for the checks of another run' }))).toBe('waiting for the checks of another run')
    })

    it('is the plan of the checks for a run that recorded no command', () => {
        expect(now(event('executor.checks', { ...at, reason: 'plan: go: tests (go test): full (the full set)' }))).toBe('Checks are running: go: tests (go test)')
    })
})

describe('repairs and waits', () => {
    it('folds a repair after a review into the stage that caused it, with its cause', () => {
        const node = { node: 'r' }
        const decided = event('decision.repair', { ...node, reason: 'repair' })
        const history = [{ at: decided.at, kind: 'repair', by: 'reel', question: 'The review found a P0 or a P1. Repair it?', choice: 'repair', reason: 'F1, F2', stage: 'review', for: '' }] as Intervention[]
        const list = entries(
            [event('artifact.published', { ...node, reason: 'review' }), event('node.completed', node), decided, event('run.repair', { reason: 'F1, F2' })],
            about({ stages: [stage('review', 'r', 'completed')], history }),
        )
        expect(heads(list)).toEqual(['review: the review found F1, F2. The agent repairs it, 1 of 2'])
    })

    it('is amber only for a wait that the answer of the person ends', () => {
        const tone = (...events: JournalEvent[]) => entries(events, about()).at(0)!.tone
        expect(tone(event('run.waiting', { reason: 'question' }))).toBe('wait')
        expect(tone(event('run.waiting', { reason: 'paused' }))).not.toBe('wait')
        const outside = (signal: string) => entries([event('external.waiting', { reason: 'release' })], { ...about(), outside: [{ name: 'release', signal, wait: 1, span: { from: '', to: '', open: true, outcome: '' } }] })[0].tone
        expect(outside('person')).toBe('wait')
        expect(outside('release')).not.toBe('wait')
    })
})

describe('what a record alone would get wrong', () => {
    const said = (type: string, reason: string) => entries([event(type, { reason })], about())[0]

    it('says a kind of failure in words, and a script of the past in no colour of now', () => {
        const failed = entries([event('attempt.failed', { node: 'f', reason: 'missing_artifact' })], about({ stages: [stage('analyze', 'f', 'failed')] }))
        expect(everything(failed[0])).not.toContain('missing_artifact')
        for (const kind of ['script.held', 'script.started']) expect(said(kind, 'deploy.sh').tone, kind).toBe('plain')
    })

    it('keeps a record of the run under the stage it came in, though the start of the stage is not held', () => {
        const list = entries([event('executor.checks', { node: 'm', reason: 'go: tests: pass' }), event('checks.left', { reason: 'go: tests, packages a/b' })], about({ stages: [stage('verify', 'm', 'completed')] }))
        expect(list).toHaveLength(1)
    })

    it('says which criteria are not proven here, and that none is left', () => {
        const words = text(said('checks.unproven', JSON.stringify([{ what: 'AC-02: the sum', left: 'go: tests' }])).parts)
        expect(words).toBe('Not proven here: AC-02: the sum, which by the agent’s word rests on go: tests')
        expect(text(said('checks.unproven', '').parts)).toBe('No criterion goes on unproven')
    })

    it('says what did not run of a merge nobody is asked about, without saying it is merged', () => {
        const words = text(said('merge.unchecked', 'go: tests (go test) — the sandbox refused it').parts)
        expect(words).toContain('go: tests (go test) — the sandbox refused it')
        expect(words).not.toContain('is merged')
    })

    it('does not give the agent what Reel wrote', () => {
        const list = entries([event('artifact.published', { node: 'h', reason: 'refusal' })], about({ stages: [stage('ship', 'h', 'completed')] }))
        expect(text(list[0].parts)).toBe('ship: a script of the project refused')
    })
})

describe('every kind of record', () => {
    it('is said in words, and never by its own name', () => {
        for (const kind of kindNames) {
            const list = entries([event(kind, { reason: 'x' })], about())
            const said = list.map(everything).join('\n')
            expect(said, kind).not.toContain(kind)
            expect(said, kind).not.toMatch(/[a-z]+_[a-z]+/)
        }
        expect(heads(entries([event('newer.kind')], about()))).toEqual(['A record this page has no words for. Raw shows it.'])
    })
})
