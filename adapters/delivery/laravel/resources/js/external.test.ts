import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, ref } from 'vue'
import RouteTable from './components/RouteTable.vue'
import RunStatus from './components/RunStatus.vue'
import TaskRoute from './components/TaskRoute.vue'
import { forgeKey, forgeWords } from './forge'
import { what, why } from './history'
import Project from './pages/Project.vue'
import type { Intervention, Outside, Run, Stage } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
afterEach(() => vi.mocked(router.post).mockReset())
// The rows of the timeline; the blocks are looked at in flow.test.ts.
beforeEach(() => localStorage.setItem('reel.route.timed', 'yes'))
afterEach(() => localStorage.clear())

const start = Date.parse('2026-12-20T09:00:00Z')
const minute = 60_000
const hour = 60 * minute
const iso = (ms: number) => new Date(ms).toISOString()
const now = start + 72 * hour

const executor = { runtime: 'claude-code', provider: 'subscription', model: 'sonnet' }
const span = { from: iso(start), to: iso(start + 10 * minute), open: false, outcome: 'completed' }
const stages: Stage[] = [{
    name: 'ship', before: false, reads: [], writes: 'pull_request', executor,
    nodes: [{ id: 'n1', status: 'completed', from: '', wrote: 'pull_request', waits: [], sums: [], maxAttempts: 1,
        attempts: [{ id: 'a1', number: 1, status: 'completed', kind: '', sums: [], span }] }],
}]
const idle = (name: string): Outside => ({ name, signal: 'person', wait: 0, span: null })
const ended: Outside = { name: 'team-review', signal: 'person', wait: 40, span: { from: iso(start + 10 * minute), to: iso(start + 10 * minute + 48 * hour), open: false, outcome: '' } }
const waits: Outside = { name: 'qa', signal: 'person', wait: 41, span: { from: iso(now - 3 * hour), to: iso(now), open: true, outcome: '' } }

const run = {
    id: 'r1', task: 'a', class: 'T1', mode: 'manual', status: 'completed', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: iso(start), strip: [], baseCommit: 'abc', readAt: iso(now),
    stages, sums: [], times: { workMs: 10 * minute, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '', judged: null,
    criteria: { items: [], source: '', error: '' }, next: '', previous: '', reach: 'pull_request', mergeSince: null, allowed: false,
    asked: null, asksMerge: false, merge: null, outside: [ended, waits],
} as unknown as Run

const show = (part: Partial<Run> = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'pull_request' },
            runs: [], now: iso(now), run: { ...run, ...part }, node: null, waiting: null,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
    })
type Page = ReturnType<typeof show>
const row = (page: Page, name: string) => page.findAll('.route .row').find((r) => r.find('button').exists() && r.find('button').text() === name)!
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)

describe('a stage outside Reel in the route', () => {
    it('says how long it took and how long it waits, in words anybody sees', () => {
        const page = show()
        expect(row(page, 'team-review').find('.clip-label').text()).toBe('completed in 48h 00m')
        expect(row(page, 'qa').find('.clip-label').text()).toBe('waiting outside for 3h 00m')
        expect(row(page, 'qa').find('.status').attributes('title')).toBe('Waiting outside')
        expect(row(page, 'qa').find('.tone-wait').exists()).toBe(true)
        expect(row(page, 'team-review').find('.status').attributes('title')).toBe('Completed')
    })

    it('goes on counting', async () => {
        const table = mount(RouteTable, { props: { stages, outside: [waits], clock: now } })
        await table.setProps({ clock: now + 2 * minute })
        expect(table.text()).toContain('waiting outside for 3h 02m')
    })

    it('takes no room from the bars of the work', () => {
        const bars = (outside?: Outside[]) => mount(RouteTable, { props: { stages, outside, clock: now } }).findAll('.clip').map((b) => b.attributes('style'))
        expect(bars()).toHaveLength(1)
        expect(bars([ended, waits])).toEqual(bars())
    })

    it('that has not begun says why, where nothing will begin it', () => {
        const words = (part: Partial<Run>) => row(show({ outside: [idle('team-review'), idle('qa')], ...part }), 'qa').find('.clip-label').text()
        expect(words({ status: 'running' })).toBe('not started')
        expect(words({ status: 'completed' })).toBe('no pull request was opened')
        expect(row(show({ outside: [{ ...waits, name: 'team-review' }, idle('qa')] }), 'qa').find('.clip-label').text()).toBe('not started')
    })
})

describe('the time outside', () => {
    const figures = (part: Partial<Run>, clock = now) => {
        const line = mount(RunStatus, { props: { run: { ...run, ...part }, clock } })
        return Object.fromEntries(line.findAll('.metrics > div').map((d) => [d.find('dt').text(), d.find('dd').text()]))
    }

    it('stands apart from the work and the waiting, and grows', () => {
        expect(figures({})).toMatchObject({ Work: '10m 00s', Waiting: 'none', Outside: '51h 00m' })
        expect(figures({}, now + hour)).toMatchObject({ Work: '10m 00s', Waiting: 'none', Outside: '52h 00m' })
    })

    it('is not named before anything waited there', () => {
        expect(figures({ outside: [idle('qa')] })).not.toHaveProperty('Outside')
        expect(figures({ outside: undefined })).not.toHaveProperty('Outside')
    })
})

describe('the wait of a stage outside', () => {
    it('is ended by the person, naming the wait that was shown', async () => {
        const page = show()
        await row(page, 'qa').find('button').trigger('click')
        const panel = page.find('.node')
        expect(panel.text()).toContain('Waiting outside')
        expect(panel.text()).toMatch(/Since\s*\d+ Dec, \d\d:\d\d/)
        await button(page, 'End the wait')!.trigger('click')
        await button(page, 'End the wait')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/runs/r1/end-external', { wait: 41 }]])
    })

    it('says in place why a press did nothing', async () => {
        const page = show()
        await row(page, 'qa').find('button').trigger('click')
        await button(page, 'End the wait')!.trigger('click')
        const options = vi.mocked(router.post).mock.calls[0][2] as { onError: (errors: Record<string, string>) => void; onFinish: () => void }
        options.onError({ action: 'Nothing was done. The wait has ended already.' })
        options.onFinish()
        await page.vm.$nextTick()
        expect(page.find('[role=alert]').text()).toContain('The wait has ended already.')
    })

    it('that is over, or has not begun, has no button', async () => {
        const page = show({ outside: [ended, idle('qa')] })
        for (const name of ['team-review', 'qa']) {
            await row(page, name).find('button').trigger('click')
            expect(page.find('.node h2').text()).toBe(name)
            expect(button(page, 'End the wait')).toBeUndefined()
        }
    })
})

it('the end of a wait is told as the person’s word, with no reason missed', () => {
    const entry: Intervention = { at: iso(now), by: 'person', stage: 'qa', kind: 'external.ended', question: '', choice: '', reason: '', for: '' }
    expect(what(entry, forgeWords())).toBe('ended the wait outside')
    expect(why(entry)).toBe('')
})

it('a new task shows the stages outside Reel as such', () => {
    const routes = { error: '', classes: [{ class: 'T1', why: '', stages: [{ name: 'ship', writes: 'pull_request', executor }, { name: 'qa', writes: '', executor: { runtime: '', provider: '', model: '' }, outside: true }] }] }
    const text = mount(TaskRoute, { props: { routes }, global: { provide: { [forgeKey as symbol]: computed(() => forgeWords()) } } }).text()
    expect(text).toContain('ship, qa (outside Reel)')
})
