import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import RunList from './components/RunList.vue'
import Project from './pages/Project.vue'
import type { Autopilot, Queue, QueueItem, Run } from './types'

const live = vi.hoisted(() => ({
    reload: vi.fn(async (_only: string[], _headers?: Record<string, string>) => true),
    request: undefined as undefined | ((part: string) => { only: string[] }),
}))
vi.mock('./socket', () => ({
    frameProps: ['runs'], reload: live.reload, choose: vi.fn(),
    useLive: (followed: { request: (part: string) => { only: string[] } }) => {
        live.request = followed.request
        return ref('live')
    },
}))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    live.reload.mockClear()
})

const item = (id: string, more: Partial<QueueItem> = {}): QueueItem => ({
    id, title: 'The ' + id, goal: 'Do ' + id + '.', class: 'T2', level: '-', priority: '3', hold: '', why: '', started: false,
    finished: false, pauseAsked: false, run: '', mode: '', waits: [], ...more,
})
const under = (id: string) => item(id, { started: true, hold: 'in_progress' })
const queue = (items: QueueItem[], more: Partial<Queue> = {}): Queue => ({
    error: '', revision: 7, items, next: '', reason: '', blocked: [], alone: [], notQueued: 0, ...more,
})
const usual = () => queue([under('busy'), item('swift'), item('later'), item('old', { finished: true })], { next: 'swift' })

const show = (read: Queue, why = '', autopilot: Autopilot = { position: 'off', suspended: '', reach: 'merge' }) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot, runs: [], decided: [], decidedCount: 0,
            now: '2026-01-01T12:00:00Z', run: null, node: null, waiting: null, first: { queue: read, why },
            journal: { run: '', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
        global: {
            stubs: { AppLayout: { template: '<div><slot name="title" /><slot /><slot name="dock" /></div>' } },
        },
    })
type Page = ReturnType<typeof show>

const block = (page: Page) => page.find('.first')
const run = (page: Page) => block(page).findAll('button').find((b) => b.text() === 'Run this task')
const newTask = (page: Page) => block(page).findAll('a').find((a) => a.text() === 'New task')!
const link = (page: Page) => block(page).findAll('a').find((a) => a.text() === 'Open the queue')
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
async function answer(errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}

describe('a project without runs', () => {
    it('counts what waits and what is under way, and leads to the queue', () => {
        const page = show(usual())
        expect(block(page).text()).toContain('No runs yet')
        expect(block(page).text()).toContain('The tasks of this project are in the queue: 2 wait and 1 is under way in Jig.')
        expect(link(page)!.attributes('href')).toBe('/projects/p/queue')
    })

    it.each([
        [[item('a')], 'in the queue: 1 waits. '],
        [[under('a'), under('b')], 'in the queue: 2 are under way in Jig. '],
    ])('leaves out a part that is 0', (items, said) => {
        expect(block(show(queue(items))).text() + ' ').toContain(said)
    })

    it('shows the next task with a button and why nothing starts it', () => {
        const page = show(usual())
        const next = page.find('.first-next')
        expect(next.text()).toContain('Next in the queue')
        expect(next.find('b').text()).toBe('swift')
        expect(next.find('.tag').text()).toBe('T2')
        expect(next.text()).toContain('The swift')
        expect(next.text()).toContain('The autopilot is off, so nothing starts by itself.')
        expect(run(page)!.classes()).toContain('primary')
        expect(newTask(page).classes()).not.toContain('primary')
    })

    it('says why the next cannot be run, in the place of the button', () => {
        const page = show(usual(), 'A session of Jig works here.')
        expect(run(page)).toBeUndefined()
        expect(page.find('.first-next').text()).toContain('It cannot be run now. A session of Jig works here.')
        expect(page.find('.first-next').text()).not.toContain('autopilot')
    })

    it('offers no start beside a hotfix', () => {
        const page = show(queue([item('swift'), under('fix')], { next: 'swift', alone: ['fix'] }))
        expect(run(page)).toBeUndefined()
        expect(page.find('.first-next').text()).toContain('Waits for fix, the hotfix.')
    })

    it('says that nothing can start', () => {
        const page = show(queue([item('a', { hold: 'waiting' })], { reason: 'waiting' }))
        expect(block(page).find('b').text()).toBe('Nothing can start now.')
        expect(block(page).text()).toContain('Every task that could go waits for another.')
        expect(page.find('.first-next').exists()).toBe(false)
        expect(newTask(page).classes()).toContain('primary')
    })

    it.each([[[]], [[item('done', { finished: true })]]])('says that the queue is empty too', (items) => {
        const page = show(queue(items))
        expect(block(page).text()).toContain('The queue is empty too. Describe the work and Reel makes a task of it.')
        expect(link(page)).toBeUndefined()
        expect(newTask(page).classes()).toContain('primary')
        expect(newTask(page).attributes('href')).toBe('/projects/p/tasks/new')
    })

    it('says why the queue cannot be read, and goes on working', () => {
        const page = show(queue([], { error: 'The queue cannot be read: it is in a newer format.' }))
        expect(block(page).find('.banner.fails[role="alert"]').text()).toBe('The queue cannot be read: it is in a newer format.')
        expect(block(page).text()).not.toContain('empty')
        expect(newTask(page).classes()).toContain('primary')
    })

    it('starts the next task once, and says that it is starting', async () => {
        const page = show(usual())
        await run(page)!.trigger('click')
        await run(page)!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs', { task: 'swift' }]])
        expect(run(page)!.attributes('disabled')).toBeDefined()
        expect(block(page).find('[role="status"]').text()).toContain('Starting swift. Reel asks git and GitHub first')
    })

    it('keeps a refusal in place', async () => {
        const page = show(usual())
        await run(page)!.trigger('click')
        await answer({ start: 'The checkout is not clean.' })
        expect(block(page).find('[role="alert"]').text()).toBe('The checkout is not clean.')
        expect(page.find('[role="dialog"]').exists()).toBe(false)
        // Also when a refresh then takes the task away.
        await page.setProps({ first: { queue: queue([under('swift')]), why: '' } })
        expect(block(page).find('[role="alert"]').text()).toBe('The checkout is not clean.')
    })

    it('asks for the account, keeps it and then starts', async () => {
        vi.useFakeTimers()
        const page = show(usual())
        await run(page)!.trigger('click')
        await answer({ start: 'Choose the GitHub account.', accounts: 'ada,bob' })
        const choice = page.find('[role="dialog"]')
        expect(choice.text()).toContain('Choose the GitHub account.')
        await choice.findAll('.accounts button')[1].trigger('click')
        await answer()
        await vi.advanceTimersByTimeAsync(10)
        expect(sent()).toEqual([
            ['/projects/p/runs', { task: 'swift' }],
            ['/projects/p/account', { login: 'bob' }],
            ['/projects/p/runs', { task: 'swift' }],
        ])
        expect(page.find('[role="dialog"]').exists()).toBe(false)
        vi.useRealTimers()
    })

    it('asks for the queue with the live refresh, and again when the window gets the focus', () => {
        const page = show(usual())
        expect(live.request!('run').only).toContain('first')
        window.dispatchEvent(new Event('focus'))
        // With the run, so that the answer of a project that has one by now leads to it.
        expect(live.reload.mock.lastCall![0]).toEqual(expect.arrayContaining(['first', 'run']))
        page.unmount()
        live.reload.mockClear()
        window.dispatchEvent(new Event('focus'))
        expect(live.reload).not.toHaveBeenCalled()
    })

    it('drops the block once a run is there, and asks for the queue no more', async () => {
        const page = show(usual())
        const started: Run = {
            id: 'r1', task: 'swift', class: 'T2', mode: 'manual', status: 'running', need: '', reason: '',
            evaluation: 'not_verified', acceptance: '', createdAt: '2026-01-01T12:00:00Z', strip: [], baseCommit: 'abc',
            readAt: '2026-01-01T12:00:00Z', stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: true, unknown: 0 },
            cancelling: false, left: '', reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false,
            merge: null, judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
        }
        await page.setProps({ run: started })
        expect(block(page).exists()).toBe(false)
        expect(live.request!('run').only).not.toContain('first')
        live.reload.mockClear()
        window.dispatchEvent(new Event('focus'))
        expect(live.reload).not.toHaveBeenCalled()
    })
})

describe('the list of runs without any', () => {
    it('leads to the queue and counts nothing', () => {
        const list = mount(RunList, { props: { project: { id: 'p', name: 'app', path: '/app' }, runs: [], now: '2026-01-01T12:00:00Z' } })
        expect(list.text()).toBe('No runs yet. Open the queue')
        expect(list.find('a').attributes('href')).toBe('/projects/p/queue')
    })
})
