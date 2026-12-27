import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import CopyId from './components/CopyId.vue'
import Project from './pages/Project.vue'
import Queue from './pages/Queue.vue'
import Specs from './pages/Specs.vue'
import answered from './specs.fixture.json?raw'
import type { QueueItem, Run } from './types'

const server = vi.hoisted(() => ({ ask: vi.fn() }))
vi.mock('./socket', () => ({
    frameProps: [], reload: vi.fn(async () => true), useLive: () => ref('live'), choose: (visit: (done: () => void) => void) => visit(() => {}),
}))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)

const writeText = vi.fn()
const clipboard = (value: unknown) => Object.defineProperty(navigator, 'clipboard', { value, configurable: true })
beforeEach(() => {
    localStorage.setItem('reel.queue.board', 'no')
    writeText.mockReset().mockResolvedValue(undefined)
    clipboard({ writeText })
    server.ask.mockReset().mockImplementation(async () => JSON.parse(answered))
    document.body.innerHTML = ''
    window.getSelection()!.removeAllRanges()
})
afterEach(() => void vi.useRealTimers())

const frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-01-01T12:00:00Z',
}
const global = { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } }

const item = (id: string, more: Partial<QueueItem> = {}): QueueItem => ({
    id, title: 'The ' + id, goal: 'Do ' + id + '.', class: 'T1', level: '-', priority: '2', hold: '', why: '', started: false,
    finished: false, pauseAsked: false, run: '', mode: '', waits: [], ...more,
})
const queue = () =>
    mount(Queue, {
        attachTo: document.body, global,
        props: {
            ...frame,
            queue: {
                error: '', revision: 1, next: '', reason: '', blocked: [], alone: [], notQueued: 0,
                items: [item('going-on', { started: true, run: 'r1', mode: 'free', hold: 'in_progress' }), item('queued-one')],
            },
        },
    })

const run = {
    id: 'r1', task: 'small-change', class: 'T1', mode: 'manual', status: 'completed', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: frame.now, strip: [], baseCommit: 'abc', readAt: frame.now,
    stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '',
    reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null,
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
} as unknown as Run

const copy = (page: VueWrapper, id: string) => page.find<HTMLButtonElement>('button[aria-label="Copy the id ' + id + '"]')
/** The words about the last press of one id's button. */
const said = (page: VueWrapper, id: string) => copy(page, id).element.parentElement!.querySelector('[role="status"]')!
async function press(page: VueWrapper, id: string) {
    await copy(page, id).trigger('click')
    await flushPromises()
}
const selected = () => window.getSelection()!.toString()
const refusal = 'The browser did not let Reel copy. The id is selected: press ⌘C.'

describe('copying a task id', () => {
    it('puts exactly the id on the clipboard from a row of the queue, queued or under way', async () => {
        const page = queue()
        await press(page, 'queued-one')
        await press(page, 'going-on')
        expect(writeText.mock.calls).toEqual([['queued-one'], ['going-on']])
    })

    it('does so from the run page', async () => {
        const page = mount(Project, {
            attachTo: document.body, global,
            props: { ...frame, run, node: null, waiting: null, journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false } },
        })
        await press(page, 'small-change')
        expect(writeText.mock.calls).toEqual([['small-change']])
    })

    it('does so from the map of a spec, where an item without a task has no button', async () => {
        const page = mount(Specs, { attachTo: document.body, global, props: frame })
        await flushPromises()
        await page.findAll('.know-item')[2]!.trigger('click')
        const of = (title: string) => page.findAll('.item').find((i) => i.find('b').text() === title)!
        expect(of('Free thing').find('button[aria-label^="Copy the id"]').exists()).toBe(false)
        await press(page, 'going')
        expect(writeText.mock.calls).toEqual([['going']])
        expect(of('Going thing').text()).toContain('Copied')
    })

    it('neither opens nor shuts the row', async () => {
        const page = queue()
        const row = () => page.find('[data-task="queued-one"] .queue-id')
        await press(page, 'queued-one')
        expect(row().attributes('aria-expanded')).toBe('false')
        await row().trigger('click')
        await press(page, 'queued-one')
        expect(row().attributes('aria-expanded')).toBe('true')
    })

    it('leaves the goal in a tooltip only while the row is shut', async () => {
        const page = queue()
        const task = () => page.find('[data-task="queued-one"] .queue-task')
        expect(task().attributes('title')).toBe('Do queued-one.')
        await page.find('[data-task="queued-one"] .queue-id').trigger('click')
        expect(task().attributes('title')).toBeUndefined()
    })

    it.each([
        ['refuses', () => writeText.mockRejectedValue(new Error('denied'))],
        ['has no clipboard', () => clipboard(undefined)],
    ])('says so and selects exactly the id when the browser %s', async (_, break_) => {
        break_()
        const page = queue()
        await press(page, 'queued-one')
        expect(said(page, 'queued-one').textContent).toContain(refusal)
        expect(said(page, 'queued-one').querySelector('code')!.textContent).toBe('queued-one')
        expect(selected()).toBe('queued-one')
        expect(document.activeElement).toBe(copy(page, 'queued-one').element)
    })

    it('keeps the note of a refusal until Escape, the focus leaving or another press', async () => {
        writeText.mockRejectedValue(new Error('denied'))
        const page = mount(CopyId, { attachTo: document.body, props: { id: 'a' } })
        const note = () => page.find('.copy-note')

        await press(page, 'a')
        // A press inside the note, to select by hand, keeps it.
        page.find<HTMLElement>('.copy-note').element.focus()
        await flushPromises()
        expect(note().exists()).toBe(true)
        await note().trigger('keydown', { key: 'Escape' })
        expect(note().exists()).toBe(false)
        expect(document.activeElement).toBe(copy(page, 'a').element)

        await press(page, 'a')
        const other = document.body.appendChild(document.createElement('button'))
        other.focus()
        await flushPromises()
        expect(note().exists()).toBe(false)

        await press(page, 'a')
        writeText.mockResolvedValue(undefined)
        await press(page, 'a')
        expect(said(page, 'a').textContent).toBe('Copied')
    })

    it('says nothing at rest, and "Copied" for two seconds from the last press', async () => {
        vi.useFakeTimers()
        const page = mount(CopyId, { attachTo: document.body, props: { id: 'a' } })
        expect(said(page, 'a').textContent).toBe('')
        await press(page, 'a')
        expect(said(page, 'a').textContent).toBe('Copied')
        vi.advanceTimersByTime(1500)
        await press(page, 'a')
        vi.advanceTimersByTime(1500)
        await flushPromises()
        expect(said(page, 'a').textContent).toBe('Copied')
        vi.advanceTimersByTime(600)
        await flushPromises()
        expect(said(page, 'a').textContent).toBe('')
    })

    it('does nothing with an answer that comes after the button is gone', async () => {
        vi.useFakeTimers()
        let answer: () => void = () => {}
        writeText.mockReturnValue(new Promise<void>((done) => (answer = done)))
        const page = mount(CopyId, { attachTo: document.body, props: { id: 'a' } })
        await copy(page, 'a').trigger('click')
        page.unmount()
        answer()
        await flushPromises()
        expect(vi.getTimerCount()).toBe(0)
    })
})
