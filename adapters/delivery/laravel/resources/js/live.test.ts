import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { follow, merge, type Handlers, type Part, type Source, type State } from './live'
import type { JournalPart } from './types'

function setup(run = 'r1', pause?: number) {
    let handlers!: Handlers
    const states: State[] = []
    const asked: Part[] = []
    const source = {
        listen: (h: Handlers) => {
            handlers = h
            return () => {}
        },
        probe: vi.fn<Source['probe']>(async () => 200),
        reconnect: vi.fn(),
        restart: vi.fn(),
    }
    const reload = vi.fn(async (part: Part) => {
        asked.push(part)
        return true
    })
    const stop = follow(source, { run: () => run, pause, reload, state: (s) => states.push(s) })
    return { handlers: () => handlers, source, reload, asked, states, stop }
}

const after = (ms: number) => vi.advanceTimersByTimeAsync(ms)

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

describe('following a run', () => {
    it('asks once on every subscription, so nothing between render and subscribe is lost', async () => {
        const t = setup()
        t.handlers().subscribed()
        await after(1000)
        t.handlers().subscribed()
        await after(1000)
        expect(t.asked).toEqual(['run', 'run'])
        expect(t.states.at(-1)).toBe('live')
    })

    it('asks for the run on its own messages and those of the project, else for the frame', async () => {
        const t = setup()
        for (const [run, part] of [['r1', 'run'], ['', 'run'], ['r2', 'frame']] as const) {
            t.asked.length = 0
            t.handlers().message({ project: 'p', run, seq: 1 })
            await after(1000)
            expect(t.asked, run).toEqual([part])
        }
    })

    // The page of all projects hears every one of them, and each answer reads them all.
    it('gathers the messages of a page that is dear to read, but not its first question', async () => {
        const t = setup('', 1000)
        t.handlers().subscribed()
        await after(200)
        expect(t.asked).toEqual(['run'])
        for (let seq = 1; seq <= 40; seq++) {
            t.handlers().message({ project: 'p' + (seq % 10), run: 'r' + seq, seq })
            await after(100)
        }
        await after(1000)
        expect(t.asked.length).toBeLessThanOrEqual(6)
        expect(t.asked.length).toBeGreaterThanOrEqual(4)
    })

    // The page does not leave its run for a newer one: only what stands around it is asked for.
    it('never asks for the run on the page because another run began', async () => {
        const t = setup('r1')
        for (let seq = 1; seq <= 3; seq++) t.handlers().message({ project: 'p', run: 'r-new', seq })
        await after(1000)
        expect(t.asked).toEqual(['frame'])
    })

    // Subscribed is not yet seen: the page still shows what it had before.
    it('is not live until the answer is here, and probes while it waits, doing no harm', async () => {
        for (const before of ['connecting', 'reconnecting']) {
            const t = setup()
            let answer!: (ok: boolean) => void
            t.reload.mockImplementation((part) => {
                t.asked.push(part)
                return new Promise<boolean>((resolve) => (answer = resolve))
            })
            if (before === 'reconnecting') t.handlers().status('unavailable')
            t.handlers().subscribed()
            await after(30_000)
            expect(t.states.at(-1) ?? 'connecting', before).toBe(before)
            expect(t.source.probe, before).toHaveBeenCalled()
            expect(t.source.reconnect).not.toHaveBeenCalled()
            expect(t.source.restart).not.toHaveBeenCalled()
            expect(t.asked, before).toEqual(['run'])
            answer(true)
            await after(1000)
            expect(t.states.at(-1)).toBe('live')
            t.source.probe.mockClear()
            await after(30_000)
            expect(t.source.probe).not.toHaveBeenCalled()
            expect(t.asked).toEqual(['run'])
            t.stop()
        }
    })

    it('does not take an answer asked for before the subscription for the one after it', async () => {
        const t = setup()
        const answers: ((ok: boolean) => void)[] = []
        t.reload.mockImplementation((part) => {
            t.asked.push(part)
            return new Promise<boolean>((resolve) => answers.push(resolve))
        })
        t.handlers().message({ project: 'p', run: 'r1', seq: 1 })
        await after(1000)
        t.handlers().status('unavailable')
        t.handlers().subscribed()
        answers[0](true)
        await after(1000)
        expect(t.states.at(-1)).toBe('reconnecting')
        answers[1](true)
        await after(1000)
        expect(t.states.at(-1)).toBe('live')
    })

    it('joins a burst into one request, and asks again for what came while it was on its way', async () => {
        const t = setup()
        let answer!: (ok: boolean) => void
        t.reload.mockImplementationOnce((part) => {
            t.asked.push(part)
            return new Promise<boolean>((resolve) => (answer = resolve))
        })
        for (let seq = 1; seq <= 5; seq++) t.handlers().message({ project: 'p', run: 'r2', seq })
        await after(1000)
        expect(t.asked).toEqual(['frame'])
        t.handlers().message({ project: 'p', run: 'r1', seq: 6 })
        t.handlers().message({ project: 'p', run: 'r2', seq: 7 })
        await after(1000)
        expect(t.asked).toEqual(['frame'])
        answer(true)
        await after(1000)
        expect(t.asked).toEqual(['frame', 'run'])
    })
})

describe('a connection that is lost', () => {
    it('is said at once, and recovery clears it and asks again', async () => {
        const t = setup()
        t.handlers().subscribed()
        await after(1000)
        t.handlers().status('reconnecting')
        expect(t.states.at(-1)).toBe('reconnecting')
        t.handlers().status('connected')
        expect(t.states.at(-1), 'connected is not yet listening').toBe('reconnecting')
        t.handlers().subscribed()
        await after(1000)
        expect(t.states.at(-1)).toBe('live')
        expect(t.asked).toEqual(['run', 'run'])
        await after(60_000)
        expect(t.source.probe).not.toHaveBeenCalled()
    })

    it('says that Reel was restarted when the page no longer lets in', async () => {
        const t = setup()
        t.source.probe.mockResolvedValue(401)
        t.handlers().subscribed()
        t.handlers().status('failed')
        await after(5000)
        expect(t.states.at(-1)).toBe('restarted')
        expect(t.source.restart).not.toHaveBeenCalled()
        // The person ran `reel serve`: the old page is of another start and loads anew, or asks again
        // where it waits for what the person is typing.
        t.source.probe.mockResolvedValue(200)
        await after(20_000)
        expect(t.source.restart.mock.calls.length).toBeGreaterThan(1)
    })

    it('does not load anew while the build that answers is still starting', async () => {
        const out = setup()
        out.source.probe.mockResolvedValue(401)
        out.handlers().subscribed()
        out.handlers().status('failed')
        await after(5000)
        out.source.probe.mockResolvedValue(503)
        await after(30_000)
        expect(out.source.restart).not.toHaveBeenCalled()
        out.source.probe.mockResolvedValue(200)
        await after(20_000)
        expect(out.source.restart).toHaveBeenCalled()

        const refused = setup()
        refused.source.probe.mockResolvedValue(503)
        refused.handlers().subscribed()
        refused.handlers().status('refused')
        await after(30_000)
        expect(refused.source.restart).not.toHaveBeenCalled()
        refused.source.probe.mockResolvedValue(200)
        await after(20_000)
        expect(refused.source.restart).toHaveBeenCalled()
    })

    it('keeps trying by itself while nobody answers, though the socket gave up', async () => {
        const t = setup()
        t.source.probe.mockRejectedValue(new Error('refused'))
        t.handlers().subscribed()
        t.handlers().status('failed')
        await after(30_000)
        expect(t.source.probe.mock.calls.length).toBeGreaterThan(3)
        expect(t.states.at(-1)).toBe('reconnecting')
        t.source.probe.mockResolvedValue(200)
        await after(5000)
        expect(t.source.reconnect).toHaveBeenCalled()
    })

    it('loads anew when the page lets in but refuses the subscription: its keys are of another start', async () => {
        // `reel serve` may run before the old page has asked and been refused.
        const t = setup()
        t.handlers().subscribed()
        t.handlers().status('reconnecting')
        t.handlers().status('refused')
        await after(10_000)
        expect(t.source.restart).toHaveBeenCalled()
    })

    it('probes too when the first connection never comes, or an answer does not', async () => {
        const never = setup()
        never.source.probe.mockResolvedValue(401)
        await after(20_000)
        expect(never.states.at(-1)).toBe('restarted')

        const lost = setup()
        lost.handlers().subscribed()
        lost.reload.mockResolvedValue(false)
        await after(1000)
        expect(lost.states.at(-1)).toBe('reconnecting')
        await after(5000)
        expect(lost.source.probe).toHaveBeenCalled()
    })

    it('stops everything when the page is left', async () => {
        const t = setup()
        t.handlers().status('failed')
        t.stop()
        await after(60_000)
        expect(t.source.probe).not.toHaveBeenCalled()
    })
})

const part = (seqs: number[], more: Partial<JournalPart> = {}): JournalPart => ({
    run: 'r1',
    events: seqs.map((seq) => ({ seq, type: 'x', actor: 'reel', reason: '', at: '', node: '', attempt: '' })),
    cursor: seqs.at(-1) ?? 0,
    before: 0,
    older: false,
    replaced: false,
    ...more,
})
const seqs = (held: { events: { seq: number }[] }) => held.events.map((e) => e.seq)

describe('the journal the page holds', () => {
    it('adds what is newer and keeps what it has', () => {
        const held = merge(merge(null, part([4, 5], { older: true })), part([6]))
        expect(seqs(held)).toEqual([4, 5, 6])
        expect(held).toMatchObject({ older: true, cursor: 6 })
    })

    it('puts older events first and does not move its cursor for them', () => {
        const held = merge(merge(null, part([4, 5], { older: true })), part([1, 2], { before: 4, cursor: 99 }))
        expect(seqs(held)).toEqual([1, 2, 4, 5])
        expect(held).toMatchObject({ older: false, cursor: 5 })
    })

    it('drops what it has when the answer could not carry all that came, or is of another run', () => {
        const held = merge(null, part([1, 2]))
        expect(seqs(merge(held, part([300, 301], { replaced: true, older: true })))).toEqual([300, 301])
        expect(seqs(merge(held, part([300, 301], { older: true })))).toEqual([300, 301])
        expect(seqs(merge(held, part([7], { run: 'r2' })))).toEqual([7])
    })
})
