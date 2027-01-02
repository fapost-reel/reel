import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { router } from '@inertiajs/vue3'
import NodePanel from './components/NodePanel.vue'
import QueueCard from './components/QueueCard.vue'
import QueueRow from './components/QueueRow.vue'
import RunRow from './components/RunRow.vue'
import TaskRuns from './components/TaskRuns.vue'
import Project from './pages/Project.vue'
import { columnOf, standing, words } from './queue'
import type { Autopilot, PullLeft, Queue, QueueItem, Run, RunEntry } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live'), reload: vi.fn(async () => true) }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
afterEach(() => {
    localStorage.clear()
    vi.mocked(router.post).mockReset()
})

const now = '2026-01-01T12:00:00Z'
const url = 'https://github.com/o/n/pull/7'
const left = (more: Partial<PullLeft> = {}): PullLeft => ({
    reason: 'the branch conflicts with main', url, do: 'Merge it yourself, or close it.', here: 'Merge it yourself here, or close it.', waits: true, again: true, looks: false, end: 42, ...more,
})
const why = 'Reel stopped waiting for its merge: the branch conflicts with main'
const item = (more: Partial<QueueItem> = {}): QueueItem => ({
    id: 'a', title: 'The a', goal: 'Do a.', class: 'T1', level: '-', priority: '1', hold: 'in_progress', why, started: true,
    finished: false, pauseAsked: false, run: '', last: 'r1', mode: 'free', waits: [], pullLeft: left(), ...more,
})
const autopilot: Autopilot = { position: 'free', suspended: '', reach: 'merge' }
const queue: Queue = { error: '', revision: 1, items: [], next: '', reason: '', blocked: [], alone: [], notQueued: 0 }

describe('a pull request Reel left, in the queue', () => {
    it('stands with what waits for the person, unless they chose it', () => {
        expect(columnOf(item())).toBe('needs')
        expect(standing(item(), queue).label).toBe('Waiting for you')
        const own = item({ pullLeft: left({ waits: false }) })
        expect(columnOf(own)).toBe('progress')
        expect(standing(own, queue).label).toBe('Held')
        expect(columnOf(item({ hold: 'paused' }))).toBe('paused')
        expect(standing(item({ hold: 'paused' }), queue).label).toBe('Paused')
    })

    it('waits for nobody while Reel is to look again, and says when', () => {
        const looks = item({ pullLeft: left({ waits: false, looks: true, do: 'Reel looks at it again by itself after 12:30.' }) })
        expect(columnOf(looks)).toBe('progress')
        expect(standing(looks, queue).label).toBe('Waits')
        expect(words(looks, queue, autopilot)).toBe(why + '. Reel looks at it again by itself after 12:30.')
    })

    it('says why and what can be done, also where the task is parked', () => {
        expect(words(item(), queue, autopilot)).toBe(why + '. Merge it yourself, or close it.')
        expect(words(item({ parked: 'staging' }), queue, autopilot)).toBe(why + '. Merge it yourself, or close it.')
        expect(words(item({ pullLeft: left({ waits: false }) }), queue, autopilot)).toBe(why + '.')
    })

    it('links the pull request on the card and on the row', () => {
        // A task under way has its name for a link on both.
        for (const view of [QueueCard, QueueRow]) {
            const page = mount(view, { props: { item: item(), queue, autopilot, at: '/projects/p', under: true } })
            const a = page.find('a[href="' + url + '"]')
            expect(a.exists()).toBe(true)
            expect(a.text()).toBe('#7 on GitHub')
            expect(a.attributes('draggable')).toBe('false')
            const none = mount(view, { props: { item: item({ pullLeft: left({ url: 'javascript:alert(1)' }) }), queue, autopilot, at: '/projects/p', under: true } })
            expect(none.findAll('a').map((l) => l.attributes('href'))).toEqual(['/projects/p/runs/r1'])
        }
    })

    it('says "no data" on the card and on the row for an address that cannot be opened', () => {
        for (const view of [QueueCard, QueueRow]) {
            for (const unusable of ['', 'javascript:alert(1)']) {
                const page = mount(view, { props: { item: item({ pullLeft: left({ url: unusable }) }), queue, autopilot, at: '/projects/p', under: true } })
                expect(page.text()).toContain('Pull request no data')
                expect(page.find('.nod').attributes('title')).toBe('Its address cannot be read.')
            }
        }
    })
})

const entry = (more: Partial<RunEntry> = {}): RunEntry => ({
    id: 'r1', task: 'a', class: 'T1', mode: 'free', status: 'completed', need: '', reason: '', evaluation: 'not_verified',
    acceptance: '', createdAt: now, strip: ['done'], asksMerge: false, pullLeft: left(), ...more,
})

describe('the lists of runs', () => {
    it('say that the run waits for the person, and only then', () => {
        const row = (run: RunEntry) => mount(RunRow, { props: { project: 'p', run, now } }).text()
        expect(row(entry())).toContain('Waiting for you')
        expect(row(entry({ pullLeft: left({ waits: false }) }))).not.toContain('Waiting for you')
        const of = (pullLeft: PullLeft) => mount(TaskRuns, { props: { runs: [entry({ pullLeft }), entry({ id: 'r0', pullLeft: null })], current: 'r1', address: '/projects/p/runs/', now } }).text()
        expect(of(left())).toContain('Waiting for you')
        expect(of(left({ waits: false }))).not.toContain('Waiting for you')
    })
})

const run = (pullLeft: PullLeft): Run => ({
    ...entry({ pullLeft }), baseCommit: 'abc', readAt: now, stages: [], sums: [],
    times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '', reach: 'merge', mergeSince: null,
    allowed: false, asked: null, merge: { merged: false, reason: 'the branch conflicts with main', left: 42 }, judged: null,
    criteria: { items: [], source: '', error: '' }, next: '', previous: '',
})
const show = (pullLeft: PullLeft) => mount(Project, {
    props: {
        projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
        runs: [], now, run: run(pullLeft), node: null, waiting: null,
        journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
    },
})
const tab = (page: ReturnType<typeof show>, name: string) => page.findAll('.run-tab').find((b) => b.text() === name)

describe('the run page of a left pull request', () => {
    it('has the decision: why, where, what can be done and "Check again"', async () => {
        const page = show(left())
        await tab(page, 'Your decision')!.trigger('click')
        const dock = page.find('.dock')
        expect(dock.text()).toContain('Waiting for you')
        expect(dock.text()).toContain('Reel stopped waiting for its merge: the branch conflicts with main')
        expect(dock.text()).toContain('Merge it yourself here, or close it.')
        expect(dock.text()).not.toContain('Merge it yourself, or close it.')
        expect(dock.find('a[href="' + url + '"]').text()).toBe('#7 on GitHub')
        await dock.findAll('button').find((b) => b.text() === 'Check again')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/runs/r1/check-again', { left: 42 }]])
    })

    it('says "no data" for an address that cannot be opened', async () => {
        const page = show(left({ url: '' }))
        await tab(page, 'Your decision')!.trigger('click')
        const nod = page.find('.dock .nod')
        expect(nod.exists()).toBe(true)
        expect(nod.attributes('title')).toBe('Its address cannot be read.')
    })

    // The server sends no end where Reel would refuse the press.
    it('offers no "Check again" in the panel of the ship stage without an end to name', () => {
        const node = { id: 'n', stage: 'ship', status: 'completed', inputs: [], attempts: [], executor: { runtime: 'reel', provider: '', model: '' }, instructionVersion: 'v', output: { id: 'o', kind: 'pull_request', digest: 'd'.repeat(64), size: 1, text: '', error: '', truncated: false, binary: false, gone: false, pull: { url, number: 7, branch: 'b', commit: 'c'.repeat(40), local: false, leftOut: [], version: { known: true, file: '', old: '', new: '' } } } }
        const panel = (end: number) => mount(NodePanel, { props: { node, baseCommit: 'c', run: { ...run(left()), merge: { merged: false, reason: 'x', left: end } } } as never })
        const presses = (end: number) => panel(end).findAll('button').map((b) => b.text())
        expect(panel(0).text()).toContain('Not merged: x')
        expect(presses(0)).not.toContain('Check again')
        expect(presses(42)).toContain('Check again')
        expect(presses(42)).not.toContain('Do not merge')
        const looks = mount(NodePanel, { props: { node, baseCommit: 'c', run: { ...run(left({ waits: false, looks: true, do: 'Reel looks at it again.' })), merge: { merged: false, reason: 'x', left: 42 } } } as never })
        expect(looks.text()).toContain('Reel looks at it again.')
        expect(looks.findAll('button').map((b) => b.text())).toEqual(expect.arrayContaining(['Do not merge', 'Check again']))
        const next = mount(NodePanel, { props: { node, baseCommit: 'c', run: { ...run(left()), merge: { merged: false, reason: 'x', left: 0, next: true } } } as never }).text()
        expect(next).toContain('The next run goes on with this pull request')
        expect(next).not.toContain('Not merged')
    })

    it('says what became of the task of a merged run', () => {
        const node = { id: 'n', stage: 'ship', status: 'completed', inputs: [], attempts: [], executor: { runtime: 'reel', provider: '', model: '' }, instructionVersion: 'v', output: { id: 'o', kind: 'pull_request', digest: 'd'.repeat(64), size: 1, text: '', error: '', truncated: false, binary: false, gone: false, pull: { url, number: 7, branch: 'b', commit: 'c'.repeat(40), local: false, leftOut: [], version: { known: true, file: '', old: '', new: '' } } } }
        const text = (task: string, why = '') => mount(NodePanel, { props: { node, baseCommit: 'c', run: { ...run(left()), merge: { merged: true, reason: '', left: 0, task, why } } } as never }).text()
        expect(text('')).toContain('Merged')
        expect(text('')).not.toContain('task')
        expect(text('waits')).toContain('Merged. Reel closes its task once no session of Jig works on it and you trust the project.')
        expect(text('open', 'the task has a later run')).toContain('Merged. Reel left its task open: the task has a later run. If that is settled and the task is still open, close it in Jig.')
    })

    it('offers no press that Reel would refuse, and asks nothing of what the person chose', async () => {
        const refused = show(left({ again: false }))
        await tab(refused, 'Your decision')!.trigger('click')
        expect(refused.find('.dock').text()).toContain('Merge it yourself here, or close it.')
        expect(refused.find('.dock').findAll('button').map((b) => b.text())).not.toContain('Check again')
        expect(tab(show(left({ waits: false })), 'Your decision')).toBeUndefined()
    })
})
