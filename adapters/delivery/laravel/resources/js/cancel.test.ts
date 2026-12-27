import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { router } from '@inertiajs/vue3'
import Project from './pages/Project.vue'
import Proposals from './components/Proposals.vue'
import type { Gate, Proposal, Run, RunEntry, Waiting } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
// What a stop looks up by itself never arrives: its buttons do not wait for it.
beforeEach(() => void vi.stubGlobal('fetch', () => new Promise(() => {})))
afterEach(() => {
    vi.mocked(router.post).mockReset()
    vi.unstubAllGlobals()
})

// The kinds of stop are the domain's: a new one is held to the same without a word here.
const model = Object.values(import.meta.glob<string>('../../../../../domain/nodes/model.go', { query: '?raw', import: 'default', eager: true }))[0]
const needs = [...model.matchAll(/^\s*Need\w+\s+Need = "(\w+)"/gm)].map((m) => m[1])

const at = '2026-01-01T12:00:00Z'
const run: Run = {
    id: 'r1', task: 'small-change', class: 'T1', mode: 'manual', status: 'waiting', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at, strip: ['waiting'], baseCommit: 'abc', readAt: at, stages: [], sums: [],
    times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '',
    reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null,
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
}
const waiting: Waiting = { need: '', reason: '', stage: 'implement', error: '', node: 'n1', stop: 7, raised: '', higher: false, questions: [] }
const gate: Gate = { digest: 'd', documents: [{ kind: 'design', node: 'n1', text: '# Design', changes: null }], questions: [] }

const show = (over: object) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], now: at, run, node: null, waiting: null,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
            ...over,
        },
    })
type Page = ReturnType<typeof show>
const stop = (over: Partial<Waiting>, depth: Partial<Run> = {}) => show({ run: { ...run, need: over.need, ...depth }, waiting: { ...waiting, ...over } })
const buttons = (page: Page) => page.findAll('.dock button, .run-controls button')
const press = (page: Page, text: string, within = '.dock') => page.findAll(within + ' button').find((b) => b.text() === text)!.trigger('click')
const cancels = () => vi.mocked(router.post).mock.calls.filter(([path]) => String(path).endsWith('/cancel')).map(([, data]) => data)

const stops: [string, Partial<Waiting>, Partial<Run>?][] = [
    ...needs.map((need): [string, Partial<Waiting>] => [need, { need }]),
    ['a need this page does not know', { need: 'something-new' }],
    ['question that can be answered', { need: 'question', questions: [{ id: 'q', text: 'Which?', options: ['a', 'b'], recommended: 'a', reason: 'r' }] }],
    ['gate that can be read', { need: 'gate', gate }],
    ['higher class', { need: 'class', raised: 'T3', higher: true }],
    ['lower class', { need: 'class', raised: 'T0', lower: true }],
    ['first class', { need: 'class', raised: 'T1', higher: true, classes: ['T0', 'T1'] }, { class: '' }],
    ['review that was repaired', { need: 'review', reReview: true }],
    ['refused by a script', { need: 'hooks', hooks: [{ gate: 'ship', path: 'a.sh' }] }],
    ['unknown outcome that may still run', { need: 'unknown', stillRuns: true }],
    ['unknown outcome of a run to be cancelled', { need: 'unknown', cancel: { by: 'you', at, why: '' } }],
]
// These leave the cancel to the header alone.
const without = ['paused', 'discussed', 'question that can be answered']

describe('cancelling a run at a stop', () => {
    it('knows the kinds of stop', () => {
        expect(needs).toEqual(expect.arrayContaining(['question', 'gate', 'send', 'stopped', 'unknown']))
    })

    it.each(stops)('takes more than one press and is never called Close: %s', async (_, over, depth) => {
        const names = buttons(stop(over, depth)).map((b) => b.text())
        expect(names.filter((name) => /close/i.test(name))).toEqual([])
        for (let i = 0; i < names.length; i++) {
            await buttons(stop(over, depth))[i].trigger('click')
            expect(cancels(), names[i]).toEqual([])
        }
    })

    it.each(stops.filter(([name]) => !without.includes(name)))('asks in place and names the stop: %s', async (_, over, depth) => {
        const page = stop(over, depth)
        await press(page, 'Cancel the run')
        expect(page.find('.dock').text()).toContain('Cancel this run?')
        await press(page, 'Keep it')
        expect(page.find('.dock').text()).not.toContain('Cancel this run?')
        await press(page, 'Cancel the run')
        await press(page, 'Cancel the run')
        expect(cancels()).toEqual([{ node: 'n1', stop: 7 }])
    })

    it('takes the reason along', async () => {
        const page = stop({ need: 'stopped' })
        await press(page, 'Cancel the run')
        await page.find('.dock [aria-label="Why the run is cancelled"]').setValue(' not needed ')
        await press(page, 'Cancel the run')
        expect(cancels()).toEqual([{ node: 'n1', stop: 7, why: 'not needed' }])
    })

    it.each(['attempts', 'send', 'unknown', 'verification'])('asks anew at the next stop of the same kind: %s', async (need) => {
        const page = stop({ need })
        await press(page, 'Cancel the run')
        await page.setProps({ waiting: { ...waiting, need } })
        expect(page.find('.dock').text()).toContain('Cancel this run?')
        await page.setProps({ waiting: { ...waiting, need, stop: 8 } })
        expect(page.find('.dock').text()).not.toContain('Cancel this run?')
    })
})

describe('cancelling a run as an agent proposes', () => {
    it('asks in place before the proposal is taken', async () => {
        const proposal: Proposal = {
            id: 6, kind: 'cancel_run', run: 'r1', task: 'small-change', reason: 'moot', client: 'Claude Code', madeAt: at, answers: [], position: '',
        }
        const page = mount(Proposals, { props: { project: 'p', proposals: [proposal] } })
        const click = (text: string) => page.findAll('button').find((b) => b.text() === text)!.trigger('click')
        const posts = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
        await click('Cancel the run of small-change')
        expect(posts()).toEqual([])
        expect(page.text()).toContain('Cancel this run?')
        // The person's cancel holds the proposal's number, so no reason is asked for that would be dropped.
        expect(page.find('[aria-label="Why the run is cancelled"]').exists()).toBe(false)
        await click('Keep it')
        expect(page.text()).not.toContain('Cancel this run?')
        await click('Cancel the run of small-change')
        await click('Cancel the run')
        expect(posts()).toEqual([['/projects/p/proposals/6/take', {}]])
    })
})

describe('a cancelled run', () => {
    const left = 'the run is cancelled, so what it changed stays: a.go, b.go'
    const cancelled = (over: Partial<Run> = {}, runs: Partial<RunEntry>[] = []) =>
        show({ run: { ...run, status: 'cancelled', left, ...over }, runs: runs.map((r) => ({ ...run, ...r })) }).find('.content').text()

    it('says which files stayed and how to start its task again', () => {
        const text = cancelled()
        expect(text).toContain(left)
        expect(text).toContain('To run small-change again, first commit, stash or undo these changes.')
    })

    it('claims nothing about files it was not told of', () => {
        const text = cancelled({ left: '' })
        expect(text).toContain('To run small-change again, the project folder must have no uncommitted changes.')
        expect(text).not.toContain('these changes')
    })

    it('gives no such advice where it would be wrong', () => {
        const advice = 'To run small-change again'
        expect(cancelled({ mode: 'free' })).not.toContain(advice)
        expect(cancelled({ status: 'completed' })).not.toContain(advice)
        expect(cancelled({}, [{ id: 'r2', status: 'running', createdAt: '2026-01-02T12:00:00Z' }, { id: 'r1' }])).not.toContain(advice)
        expect(cancelled({}, [{ id: 'r1' }, { id: 'r0', createdAt: '2025-12-31T12:00:00Z' }])).toContain(advice)
    })
})
