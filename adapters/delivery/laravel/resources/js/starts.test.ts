import { router } from '@inertiajs/vue3'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Project from './pages/Project.vue'
import Queue from './pages/Queue.vue'
import type { Frame, Queue as Read, QueueItem, Run, RunEntry } from './types'

vi.mock('./socket', () => ({
    frameProps: ['runs'], reload: vi.fn(async () => true), useLive: () => ref('live'), choose: (visit: (done: () => void) => void) => visit(() => {}),
}))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() }, usePage: () => ({ url: '/' }),
}))

type Held = Record<string, { why: string; run?: string }>
/** What the daemon answers each question with, until a test says otherwise. */
let held: Held
const answer = (of: Held, url: string) => {
    const tasks = new URL(url, 'http://reel').searchParams.getAll('task')
    return { ok: true, json: async () => ({ tasks: tasks.map((task) => ({ task, why: of[task]?.why ?? '', run: of[task]?.run ?? '' })) }) }
}
const daemon = vi.fn(async (url: string) => answer(held, url))
const asked = () => daemon.mock.calls.map(([url]) => new URL(url, 'http://reel').searchParams.getAll('task'))

enableAutoUnmount(afterEach)
beforeEach(() => {
    held = {}
    daemon.mockReset().mockImplementation(async (url) => answer(held, url))
    vi.stubGlobal('fetch', daemon)
    vi.mocked(router.post).mockReset()
    localStorage.clear()
    document.body.innerHTML = ''
})
afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
})

const item = (id: string, more: Partial<QueueItem> = {}): QueueItem => ({
    id, title: 'The ' + id, goal: 'Do ' + id + '.', class: 'T1', level: '-', priority: '1', hold: '', why: '', started: false,
    finished: false, pauseAsked: false, run: '', mode: '', waits: [], ...more,
})
const items = () => [item('a'), item('b'), item('mine', { pauseAsked: true }), item('jig', { hold: 'paused' }), item('goes', { started: true, run: 'r2' }), item('done', { finished: true })]
const queue: Read = { error: '', revision: 7, items: items(), next: 'a', reason: '', blocked: [], alone: [], notQueued: 0 }
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'merge' }, runs: [], now: '2026-01-01T12:00:00Z',
}
const entry = (id: string, status: string) => ({ id, task: 'z', status, need: '', reason: '', createdAt: frame.now, asksMerge: false }) as RunEntry
const layout = { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } }
const clean = 'The checkout /app is not clean: commit or stash the changes, then run again.'
const manual = 'The manual run of z works in the checkout: finish or cancel it, then run again.'

async function onQueue(runs: RunEntry[] = []) {
    const page = mount(Queue, { props: { ...frame, runs, queue }, attachTo: document.body, global: { stubs: layout } })
    await flushPromises()
    return page
}
const card = (page: VueWrapper, id: string) => page.find('[data-task="' + id + '"]')
const press = async (page: VueWrapper, name: string) => {
    await page.findAll('button').find((b) => b.text() === name)!.trigger('click')
    await flushPromises()
}

describe('what holds a start by hand, on the queue', () => {
    it('is asked for the tasks that can be run, in one question, and said at each with the run that holds it', async () => {
        held = { a: { why: manual, run: 'r1' } }
        const page = await onQueue()
        expect(asked()).toEqual([['a', 'b']])
        const why = card(page, 'a').find('.held')
        expect(why.text()).toContain('Cannot be run by hand now: ' + manual)
        expect(why.find('[title]').attributes('title')).toBe(manual)
        expect(why.find('a').attributes('href')).toBe('/projects/p/runs/r1')
        expect(why.find('a').attributes('draggable')).toBe('false')
        expect(card(page, 'a').find('button[aria-label="Run a"]').attributes('disabled')).toBeUndefined()
        // Said once above the board too, where it can be asked again.
        expect(page.find('.held-said').text()).toContain(manual)
        held = {}
        await press(page, 'Check again')
        expect(page.find('.held').exists()).toBe(false)
        expect(page.find('.held-said').exists()).toBe(false)
    })

    it('leaves a task that nothing holds as it was', async () => {
        daemon.mockImplementation(() => new Promise(() => {}))
        const before = card(await onQueue(), 'b').html()
        daemon.mockImplementation(async (url) => answer(held, url))
        held = { a: { why: clean } }
        const page = await onQueue()
        expect(card(page, 'b').html()).toBe(before)
        // With no run that holds it there is nothing to open.
        expect(card(page, 'a').find('.held a').exists()).toBe(false)
    })

    it('is said in the list too', async () => {
        localStorage.setItem('reel.queue.board', 'no')
        held = { a: { why: manual, run: 'r1' } }
        const page = await onQueue()
        expect(page.find('.queue-row[data-task="a"] .held').text()).toContain(manual)
        expect(page.find('.queue-row[data-task="a"] .held a').attributes('href')).toBe('/projects/p/runs/r1')
        expect(page.find('.queue-row[data-task="b"] .held').exists()).toBe(false)
    })

    it('goes once the run that held it ends, and is not asked for again while nothing of that changed', async () => {
        held = { a: { why: manual, run: 'r1' } }
        const page = await onQueue([entry('r1', 'running')])
        await page.setProps({ runs: [entry('r1', 'waiting')] })
        expect(asked()).toHaveLength(1)
        held = {}
        await page.setProps({ runs: [entry('r1', 'completed')] })
        await flushPromises()
        expect(asked()).toHaveLength(2)
        expect(page.find('.held').exists()).toBe(false)
    })

    it('is not asked again when the same tasks are only put in another order', async () => {
        const page = await onQueue()
        await page.setProps({ queue: { ...queue, items: [...items()].reverse() } })
        expect(asked()).toHaveLength(1)
    })

    it('is asked again when the window gets the focus, no more than once in 30 s', async () => {
        vi.useFakeTimers({ toFake: ['Date'] })
        await onQueue()
        window.dispatchEvent(new Event('focus'))
        expect(asked()).toHaveLength(1)
        vi.setSystemTime(Date.now() + 30_000)
        window.dispatchEvent(new Event('focus'))
        expect(asked()).toHaveLength(2)
    })

    it('is asked again after a refused start', async () => {
        const page = await onQueue()
        held = { a: { why: clean } }
        await card(page, 'a').find('button[aria-label="Run a"]').trigger('click')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ start: clean })
        options.onFinish!({} as never)
        await flushPromises()
        expect(card(page, 'a').find('.held').text()).toContain(clean)
    })

    it('says nothing where there is no answer, and takes back what it said', async () => {
        held = { a: { why: clean } }
        const page = await onQueue()
        daemon.mockImplementation(async () => ({ ok: false, status: 500, json: async () => ({ tasks: [] }) }))
        await press(page, 'Check again')
        expect(page.find('.held').exists()).toBe(false)
        expect(page.find('.held-said').exists()).toBe(false)
    })

    it('asks once however often "Check again" is pressed, and says that it asks', async () => {
        held = { a: { why: clean } }
        const page = await onQueue()
        const before = asked().length
        let come = () => {}
        daemon.mockImplementationOnce((url) => new Promise((done) => (come = () => done(answer({ a: { why: clean } }, url)))))
        await press(page, 'Check again')
        const button = page.find<HTMLButtonElement>('.held-said button')
        expect([button.text(), button.element.disabled]).toEqual(['Checking', true])
        await button.trigger('click')
        expect(asked()).toHaveLength(before + 1)
        come()
        await flushPromises()
        expect([button.text(), button.element.disabled]).toEqual(['Check again', false])
    })

    it('drops an answer to an earlier question that comes late', async () => {
        let late = () => {}
        daemon.mockImplementationOnce((url) => new Promise((done) => (late = () => done(answer({ a: { why: clean } }, url)))))
        const page = await onQueue([entry('r1', 'running')])
        await page.setProps({ runs: [] })
        await flushPromises()
        late()
        await flushPromises()
        expect(asked()).toHaveLength(2)
        expect(page.find('.held').exists()).toBe(false)
    })
})

const run: Run = {
    id: 'r1', task: 'a', class: 'T2', mode: 'manual', status: 'cancelled', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: frame.now, strip: ['cancelled'], baseCommit: 'abc', readAt: frame.now,
    stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '', judged: null,
    criteria: { items: [], source: '', error: '' }, next: '', previous: '', reach: 'merge', mergeSince: null, allowed: false,
    asked: null, asksMerge: false, merge: null, pause: null, stoppable: null, stopped: null, held: false,
}
async function onRun(ran: Partial<Run> = {}) {
    const page = mount(Project, {
        attachTo: document.body,
        props: { ...frame, run: { ...run, ...ran }, node: null, waiting: null, journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false } },
    })
    await flushPromises()
    return page
}
const guess = 'the project folder must have no uncommitted changes'

describe('what holds a start by hand, on the page of a run that can be run again', () => {
    it('says the real reason beside "Run again", with the run that holds it', async () => {
        held = { a: { why: manual, run: 'r9' } }
        const page = await onRun()
        expect(asked()).toEqual([['a']])
        expect(page.find('.held-said').text()).toContain('Cannot be run by hand now: ' + manual)
        expect(page.find('.held-said a').attributes('href')).toBe('/projects/p/runs/r9')
        expect(page.text()).not.toContain(guess)
        expect(page.findAll('button').find((b) => b.text() === 'Run again')!.attributes('disabled')).toBeUndefined()
        held = {}
        await press(page, 'Check again')
        expect(page.find('.held-said').exists()).toBe(false)
        expect(page.text()).not.toContain(guess)
    })

    it('keeps its guess until there is an answer, and asks nothing where there is no "Run again"', async () => {
        daemon.mockImplementation(async () => ({ ok: false, status: 500, json: async () => ({ tasks: [] }) }))
        expect((await onRun()).text()).toContain(guess)
        daemon.mockClear()
        await onRun({ status: 'completed' })
        expect(asked()).toEqual([])
    })
})
