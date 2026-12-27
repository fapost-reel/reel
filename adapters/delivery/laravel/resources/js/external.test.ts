import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, ref } from 'vue'
import Journal from './components/Journal.vue'
import JournalRaw from './components/JournalRaw.vue'
import ReviewRounds from './components/ReviewRounds.vue'
import RouteTable from './components/RouteTable.vue'
import RunStatus from './components/RunStatus.vue'
import TaskRoute from './components/TaskRoute.vue'
import { forgeKey, forgeWords } from './forge'
import { what, why } from './history'
import Project from './pages/Project.vue'
import type { Intervention, JournalEvent, Outside, Review, Reviewer, ReviewRound, ReviewWait, Run, Stage } from './types'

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

const wait = (from: number, to: number | null = null): ReviewWait => ({ from: iso(from), to: to === null ? null : iso(to), why: '' })
const unknown = (why: ReviewWait['why']): ReviewWait => ({ from: null, to: null, why })
const round = (part: Partial<ReviewRound> = {}): ReviewRound => ({ verdict: 'commented', reviewed: true, review: wait(start, start + hour), fixes: null, ...part })
const reviewer = (part: Partial<Reviewer> = {}): Reviewer => ({ name: 'alice', kind: 'person', state: 'done', rounds: [round()], ...part })
const review = (part: Partial<Review> = {}): Review => ({ read: true, over: false, error: '', unread: '', unreadAt: null, rounds: 1, reviewers: [reviewer()], ...part })

describe('the review of the pull request', () => {
    const section = (part: Partial<Review>, clock = now) =>
        mount(ReviewRounds, { props: { review: review(part), clock }, global: { provide: { [forgeKey as symbol]: computed(() => forgeWords()) } } })
    /** The cells of each row, without the reviewer and the state, which stand once for all the rounds. */
    const cells = (page: ReturnType<typeof section>) => page.findAll('tbody tr').map((r) => r.findAll('td.round-cell').map((c) => c.text()))

    it('stands under the route of a run that opened one, and nowhere else', () => {
        expect(show({ review: review() }).find('[aria-label="Review"]').text()).toContain('alice')
        expect(show({ review: null }).find('[aria-label="Review"]').exists()).toBe(false)
        expect(show().find('[aria-label="Review"]').exists()).toBe(false)
    })

    it('says that it was not read yet, and that nobody was asked', () => {
        const unread = section({ read: false, rounds: 0, reviewers: [] })
        expect(unread.text()).toContain('Not read yet')
        expect(unread.text()).not.toMatch(/\d/)
        expect(section({ rounds: 0, reviewers: [] }).text()).toContain('Nobody was asked and nobody has reviewed')
    })

    it('counts the rounds, with a row for each', () => {
        const page = section({ rounds: 2, reviewers: [reviewer({ state: 'follow_up', rounds: [
            round({ verdict: 'changes_requested', fixes: wait(start + hour, start + 3 * hour) }),
            round({ verdict: 'approved', review: wait(start + 3 * hour, start + 3 * hour + 5 * minute) }),
        ] })] })
        expect(page.find('h2').text()).toBe('Review: 2 rounds')
        expect(section({}).find('h2').text()).toBe('Review: 1 round')
        expect(page.findAll('th[scope=rowgroup]').map((h) => h.text())).toEqual(['alice'])
        expect(page.text()).toContain('follow-up')
        expect(cells(page)).toEqual([['1', 'asked for changes', '1h 00m', '2h 00m'], ['2', 'approved', '5m 00s', 'none']])
    })

    it('says whose turn it is in words', () => {
        const words = (state: Reviewer['state']) => section({ reviewers: [reviewer({ state })] }).find('.review-state').text()
        expect(words('new')).toBe('new')
        expect(words('author')).toBe('waiting for the author')
        expect(words('done')).toBe('done')
        expect(words('')).toBe('no data')
    })

    it('goes on counting what still waits', async () => {
        const page = section({ rounds: 0, reviewers: [reviewer({ state: 'new', rounds: [round({ verdict: '', reviewed: false, review: wait(now - 3 * hour) })] })] })
        expect(cells(page)).toEqual([['1', 'not yet', '3h 00m so far', 'none']])
        await page.setProps({ clock: now + 2 * minute })
        expect(cells(page)[0][2]).toBe('3h 02m so far')
    })

    it('has no number for what nobody knows, and says why', () => {
        const page = section({ reviewers: [reviewer({ rounds: [round({ review: unknown('not_asked'), fixes: unknown('untold') }), round({ review: unknown('overlapped') })] })] })
        expect(cells(page).map((c) => c.slice(2))).toEqual([['no data', 'no data'], ['no data', 'none']])
        const why = page.findAll('.nod').map((n) => n.attributes('title'))
        expect(why[0]).toContain('asked')
        expect(why[1]).toContain('GitHub')
        expect(why[2]).toContain('pushed')
        expect(new Set(why).size).toBe(3)
    })

    it('names whom the forge does not name, and tells a bot and a team', () => {
        const names = section({ reviewers: [
            reviewer({ name: '', kind: 'team' }), reviewer({ name: 'core', kind: 'team' }), reviewer({ name: 'copilot', kind: 'bot' }), reviewer({ name: '' }),
        ] }).findAll('th[scope=rowgroup]').map((h) => h.text())
        expect(names).toEqual(['a team GitHub does not name', 'core team', 'copilot bot', 'an account GitHub does not name'])
    })

    it('says since when it is not read and why, and stops the waits there', () => {
        const at = now - hour
        const page = section({ unread: 'first may not read it', unreadAt: iso(at), reviewers: [reviewer({ state: 'new', rounds: [round({ reviewed: false, review: wait(now - 3 * hour) })] })] }, now + 9 * hour)
        expect(page.find('.banner').text()).toMatch(/^GitHub has not been read since \d+ Dec, \d\d:\d\d: first may not read it$/)
        expect(cells(page)[0][2]).toBe('2h 00m')
        const never = section({ read: false, unread: 'Reel does not read reviews on GitLab yet', unreadAt: iso(at), rounds: 0, reviewers: [] })
        expect(never.find('.banner').text()).toBe('Reel does not read reviews on GitLab yet')
        expect(never.text()).not.toContain('Not read yet')
    })

    it('that cannot be opened says so in its place', () => {
        const page = section({ error: 'The file was changed.', rounds: 0, reviewers: [] })
        expect(page.text()).toContain('The file was changed.')
        expect(page.text()).not.toContain('Nobody')
    })
})

describe('a stage that the approval ends', () => {
    const open = (part: Partial<Outside> = {}): Outside => ({ ...waits, name: 'team-review', signal: 'approved', ...part })
    const panel = async (part: Partial<Outside>, more: Partial<Run> = {}) => {
        const page = show({ outside: [open(part)], ...more })
        await row(page, 'team-review').find('button').trigger('click')
        return page.find('.node')
    }

    it('says what ends it and asks nothing of the person', async () => {
        const said = await panel({})
        expect(said.text()).toContain('when the pull request is approved, or when you say that it is over')
        expect(said.find('.tone-wait').exists()).toBe(false)
        expect(said.findAll('button').map((b) => b.text())).toEqual(['End the wait'])
    })

    it('is the person’s to end once no approval is read any more, and says why', async () => {
        const over = await panel({ stuck: 'over' })
        expect(over.text()).toContain('The pull request is over')
        expect(over.find('.tone-wait').exists()).toBe(true)
        const unread = await panel({ stuck: 'unread' }, { review: review({ unread: 'first may not read it', unreadAt: iso(now) }) })
        expect(unread.text()).toContain('first may not read it')
        expect(unread.find('.tone-wait').exists()).toBe(true)
        for (const said of [over, unread]) expect(said.text()).toContain('when you say that it is over')
        for (const said of [over, unread]) expect(said.text()).not.toContain('is approved, or')
    })
})

it('the journal tells of a reading without its digest', () => {
    const event = (seq: number, type: string, reason: string) => ({ seq, at: iso(now), type, actor: 'reel', reason, node: '', attempt: '' }) as unknown as JournalEvent
    const digest = 'e'.repeat(64)
    const page = show({ review: review() , outside: [] })
    expect(page.exists()).toBe(true)
    for (const component of [Journal, JournalRaw]) {
        const text = mount(component as typeof JournalRaw, { props: { events: [event(1, 'pull.reviews', digest + ' over'), event(2, 'pull.reviews_unread', 'over: github: no account')], stages: [], older: false, live: false, history: [], now } as never }).text()
        expect(text).not.toContain('eeee')
        expect(text).toContain('no account')
        expect(text).not.toContain('over: ')
    }
})

it('an end that Reel read is not told as the person’s word', () => {
    const entry: Intervention = { at: iso(now), by: 'reel', stage: 'team-review', kind: 'external.ended', question: '', choice: '', reason: '', for: '' }
    expect(what(entry, forgeWords())).toBe('saw the pull request approved, which ended the wait outside')
    expect(why(entry)).toBe('')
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
