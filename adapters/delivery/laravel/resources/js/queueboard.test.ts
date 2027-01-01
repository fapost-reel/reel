import { router } from '@inertiajs/vue3'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import Queue from './pages/Queue.vue'
import QueueBoard from './components/QueueBoard.vue'
import QueueRow from './components/QueueRow.vue'
import type { Frame, Queue as Read, QueueItem } from './types'

vi.mock('./socket', () => ({
    frameProps: ['runs'], reload: vi.fn(async () => true), useLive: () => ref('live'), choose: (visit: (done: () => void) => void) => visit(() => {}),
}))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { post: vi.fn() }, usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    localStorage.clear()
    // The page asks what holds a start; here nothing answers.
    vi.stubGlobal('fetch', () => new Promise(() => {}))
    vi.mocked(router.post).mockReset()
    document.body.innerHTML = ''
})

const item = (id: string, priority: string, more: Partial<QueueItem> = {}): QueueItem => ({
    id, title: 'The ' + id, goal: 'Do ' + id + '.', class: 'T1', level: '-', priority, hold: '', why: '', started: false,
    finished: false, pauseAsked: false, run: '', mode: '', waits: [], ...more,
})
const queue = (items: QueueItem[], more: Partial<Read> = {}): Read => ({ error: '', revision: 7, items, next: 'a', reason: '', blocked: [], alone: [], notQueued: 0, ...more })
const usual = () => [
    item('asks', '1', { started: true, run: 'r1', hold: 'stopped' }),
    item('runs', '1', { started: true, run: 'r2', hold: 'in_progress' }),
    item('a', '1'), item('b', '2'), item('stub', '2', { hold: 'stub' }),
    item('later', '3', { hold: 'waiting', waits: [{ ref: 'task:later', on: 'task:a', state: 'not_started', stop: '', reason: 'it needs a' }] }),
    item('mine', '3', { pauseAsked: true }), item('jig', '4', { hold: 'paused' }), item('done', '1', { finished: true }),
]
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'merge' }, runs: [], now: '2026-01-01T12:00:00Z',
}
async function show(read = queue(usual())) {
    const page = mount(Queue, { props: { ...frame, queue: read }, attachTo: document.body, global: { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } } })
    return page
}
const view = (page: VueWrapper, name: string) => page.findAll('.seg button').find((b) => b.text() === name)!
const column = (page: VueWrapper, key: string) => page.find('.on-' + key)
const card = (page: VueWrapper, id: string) => page.find('[data-task="' + id + '"]')
const button = (page: VueWrapper, label: string) => page.find('button[aria-label="' + label + '"]')
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
/** Takes a card to a column and says whether the column took it. */
async function drag(page: VueWrapper, id: string, to: string) {
    await card(page, id).trigger('dragstart')
    await column(page, to).trigger('dragover')
    const taken = column(page, to).classes('target')
    await column(page, to).trigger('drop')
    await card(page, id).trigger('dragend')
    return taken
}
const change = (data: object) => ['/projects/p/queue/change', { ...data, revision: 7 }]

describe('the queue as a board', () => {
    it('stands first; the list is beside it, and what was chosen is remembered', async () => {
        const make = () => mount(Queue, { props: { ...frame, queue: queue(usual()) }, global: { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } } })
        const page = make()
        expect(page.find('.board').exists()).toBe(true)
        await view(page, 'List').trigger('click')
        expect(page.find('.board').exists()).toBe(false)
        page.unmount()
        const again = make()
        expect(again.find('.board').exists()).toBe(false)
        expect(again.findAll('.queue-row')).toHaveLength(8)
        await view(again, 'Board').trigger('click')
        expect(again.find('.board').exists()).toBe(true)
    })

    it('shows the tasks that are under way beside the queue too, each where its run stands', () => {
        const out = (id: string, more: Partial<QueueItem>) => item(id, '-', { started: true, outside: true, ...more })
        const page = mount(QueueBoard, { props: { at: '/projects/p', autopilot: frame.autopilot, queue: queue([], { beside: [
            out('asks-me', { run: 'r7', hold: 'stopped' }), out('merges', { last: 'r8', hold: 'in_progress', asks: true }),
            out('goes', { run: 'r9', hold: 'in_progress' }), out('open', { last: 'r10', hold: 'in_progress', why: 'its stages are over' }),
        ] }) } })
        const ids = (key: string) => column(page, key).findAll('[data-task]').map((c) => c.attributes('data-task'))
        expect(ids('needs')).toEqual(['asks-me', 'merges'])
        expect(ids('progress')).toEqual(['goes', 'open'])
        expect(card(page, 'merges').text()).toContain('It asks whether to merge.')
        expect(card(page, 'merges').find('a').attributes('href')).toBe('/projects/p/runs/r8')
        expect(card(page, 'goes').text()).toContain('Not in the queue')
        // Its run can be paused; one whose stages are over has nothing left to pause.
        expect(button(page, 'Pause goes').exists()).toBe(true)
        expect(button(page, 'Pause open').exists()).toBe(false)
        expect(card(page, 'open').attributes('draggable')).toBe('false')
    })

    it('has each unfinished task in one column, told by its state', async () => {
        const page = await show()
        const held = () => page.findAll('.board-column').map((c) => [c.find('h2').text(), c.findAll('.board-card').map((t) => t.attributes('data-task'))])
        expect(held()).toEqual([
            ['Waiting for you 1', ['asks']], ['In progress 1', ['runs']], ['Backlog 4', ['a', 'b', 'stub', 'later']], ['Paused 2', ['mine', 'jig']],
        ])
        // On Jig's staging flow there are two columns more, and a task paused at a question is set aside.
        await page.setProps({ queue: queue([
            item('asks', '1', { started: true, run: 'r1', hold: 'stopped', runPaused: true }),
            item('sent', '1', { started: true, hold: 'closed', parked: 'review' }), item('tried', '1', { started: true, hold: 'closed', parked: 'staging' }),
        ], { staging: true }) })
        expect(held()).toEqual([
            ['Waiting for you 0', []], ['In progress 0', []], ['Review 1', ['sent']], ['On staging 1', ['tried']], ['Backlog 0', []], ['Paused 1', ['asks']],
        ])
        expect(card(page, 'asks').text()).toContain('Its run waits for you. After your answer it pauses.')
    })

    it('folds a column into a strip that still takes a drop, and remembers it', async () => {
        const page = await show()
        await column(page, 'paused').find('h2 button').trigger('click')
        expect(column(page, 'paused').find('.board-card').exists()).toBe(false)
        expect(column(page, 'paused').find('h2').text()).toBe('Paused 2')
        expect(await drag(page, 'b', 'paused')).toBe(true)
        expect(posted()).toEqual([change({ op: 'request', task: 'b' })])
        page.unmount()
        const again = await show()
        expect(column(again, 'paused').classes('folded')).toBe(true)
        expect(column(again, 'backlog').classes('folded')).toBe(false)
    })

    it('says on a card what it is, what holds it and which goes next, and leads to its run', async () => {
        const page = await show()
        expect(card(page, 'asks').find('a').attributes('href')).toBe('/projects/p/runs/r1')
        expect(card(page, 'a').text()).toContain('Goes next')
        expect(card(page, 'a').text()).toContain('P1')
        expect(card(page, 'b').text()).not.toContain('Goes next')
        expect(card(page, 'later').text()).toContain('After a, which has not started')
        expect(card(page, 'jig').text()).toContain('jig task resume jig')
    })

    it('orders within a column by dragging and by its buttons, with the priority of the card it is put beside', async () => {
        const page = await show()
        await card(page, 'b').trigger('dragstart')
        await card(page, 'a').trigger('dragover', { clientY: -1 })
        expect(card(page, 'a').text()).toContain('P2 → P1')
        await card(page, 'a').trigger('drop')
        await button(page, 'Move a down').trigger('click')
        expect(posted()).toEqual([change({ op: 'move', task: 'b', place: 'before', anchor: 'a', priority: 1 })])
        vi.mocked(router.post).mock.lastCall![2]!.onFinish!({} as never)
        await button(page, 'Move a down').trigger('click')
        expect(posted()[1]).toEqual(change({ op: 'move', task: 'a', place: 'after', anchor: 'b', priority: 2 }))
        expect(button(page, 'Move a up').exists()).toBe(false)
    })

    it('pauses by a drop on Paused from every column, and takes it back by a drop out of it', async () => {
        const page = await show(queue([...usual(), item('held', '1', { started: true, run: 'r3', hold: 'paused', runPaused: true, paused: { node: 'n1', stop: 4 } })]))
        for (const [id, to] of [['b', 'needs'], ['asks', 'backlog'], ['jig', 'backlog'], ['mine', 'paused']]) expect(await drag(page, id, to)).toBe(false)
        expect(posted()).toEqual([])
        for (const [id, to] of [['b', 'paused'], ['runs', 'paused'], ['asks', 'paused'], ['mine', 'backlog'], ['held', 'progress']]) {
            expect(await drag(page, id, to)).toBe(true)
            vi.mocked(router.post).mock.lastCall![2]!.onFinish!({} as never)
        }
        expect(posted()).toEqual([
            change({ op: 'request', task: 'b' }), ['/projects/p/runs/r2/pause', {}], ['/projects/p/runs/r1/pause', {}],
            change({ op: 'cancel', task: 'mine' }), ['/projects/p/runs/r3/resume', { node: 'n1', stop: 4 }],
        ])
    })

    it('starts a run by a drop on In progress and by the button, and stays on the board', async () => {
        const page = await show()
        const start = (task: string) => ['/projects/p/runs', { task, stay: true }]
        const over = () => { const o = vi.mocked(router.post).mock.lastCall![2]!; o.onSuccess!({} as never); o.onFinish!({} as never) }
        expect(await drag(page, 'b', 'progress')).toBe(true)
        expect(page.find('.queue').text()).toContain('Starting b.')
        // One start at a time.
        await button(page, 'Run a').trigger('click')
        expect(posted()).toEqual([start('b')])
        over()
        await nextTick()
        expect(page.find('.queue').text()).not.toContain('Starting b.')
        await button(page, 'Run a').trigger('click')
        expect(posted()[1]).toEqual(start('a'))
        vi.mocked(router.post).mock.lastCall![2]!.onError!({ start: 'The run of b works in the checkout.' })
        await nextTick()
        expect(page.find('[role="alert"]').text()).toBe('The run of b works in the checkout.')
        over()
        // Out of a pause the task is given back to the queue first.
        expect(await drag(page, 'mine', 'progress')).toBe(true)
        expect(posted()[2]).toEqual(change({ op: 'cancel', task: 'mine' }))
        over()
        await flushPromises()
        await vi.waitFor(() => expect(posted()[3]).toEqual(start('mine')))
        expect(posted()).toHaveLength(4)
    })

    it('asks before a start that passes over what the task waits for', async () => {
        const page = await show()
        await drag(page, 'later', 'progress')
        expect(posted()).toEqual([])
        expect(page.find('[role="dialog"]').text()).toContain('later waits for a, which has not started.')
        await page.findAll('[role="dialog"] button').find((b) => b.text() === 'Cancel')!.trigger('click')
        expect(page.find('[role="dialog"]').exists()).toBe(false)
        await drag(page, 'later', 'progress')
        await page.findAll('[role="dialog"] button').find((b) => b.text() === 'Run it anyway')!.trigger('click')
        expect(posted()).toEqual([['/projects/p/runs', { task: 'later', stay: true }]])
    })

    it('has a task of the queue whose merge is ahead with what is under way, without a pause that would hold nothing', () => {
        const over = (id: string, more: Partial<QueueItem>) => item(id, '1', { started: true, last: 'r8', hold: 'in_progress', ...more })
        const page = mount(QueueBoard, { props: { at: '/projects/p', autopilot: frame.autopilot, queue: queue([over('merges', { asks: true }), over('open', {})]) } })
        expect(column(page, 'needs').find('[data-task]').attributes('data-task')).toBe('merges')
        expect(column(page, 'progress').find('[data-task]').attributes('data-task')).toBe('open')
        for (const id of ['merges', 'open']) expect(card(page, id).findAll('.board-moves button')).toHaveLength(0)
    })

    it('has a task whose card on the board of the team asks with what waits for the person', () => {
        const page = mount(QueueBoard, { props: { at: '/projects/p', autopilot: frame.autopilot, queue: queue([item('a', '1', { card: true, last: 'r1' })]) } })
        expect(column(page, 'needs').text()).toContain('The card of its issue asks for your word.')
        expect(button(page, 'Pause a').exists()).toBe(true)
        expect(button(page, 'Run a').exists()).toBe(true)
    })

    it('has a task with a message to the team there too, unless it is paused', () => {
        const read = queue([item('a', '1', { message: 'r1', started: true, hold: 'in_progress', last: 'r1' }), item('b', '2', { message: 'r2', hold: 'paused', last: 'r2' })])
        const page = mount(QueueBoard, { props: { at: '/projects/p', autopilot: frame.autopilot, queue: read } })
        expect(column(page, 'needs').findAll('[data-task]').map((t) => t.attributes('data-task'))).toEqual(['a'])
        expect(column(page, 'needs').text()).toContain('A message to the team asks for your word.')
        expect(column(page, 'paused').find('[data-task]').attributes('data-task')).toBe('b')
    })

    it('leads to the run whose message asks while it says so, and else to the run of the task', () => {
        const live = { started: true, hold: 'in_progress', run: 'new', message: 'old' }
        const read = queue([item('a', '1', live), item('b', '1', { ...live, card: true }), item('c', '1', { ...live, runPaused: true }), item('d', '1', { ...live, message: '' })])
        const page = mount(QueueBoard, { props: { at: '/projects/p', autopilot: frame.autopilot, queue: read } })
        const leads = (id: string) => card(page, id).find('a').attributes('href')
        expect(['a', 'b', 'c', 'd'].map(leads)).toEqual(['old', 'new', 'new', 'new'].map((run) => '/projects/p/runs/' + run))
        const row = mount(QueueRow, { props: { item: read.items[0], queue: read, autopilot: frame.autopilot, at: '/projects/p', under: true } })
        expect(row.find('a').attributes('href')).toBe('/projects/p/runs/old')
    })

    it('asks before a start of a task without a goal', async () => {
        const page = await show()
        await button(page, 'Run stub').trigger('click')
        expect(posted()).toEqual([])
        expect(page.find('[role="dialog"]').text()).toContain('no goal yet')
    })

    it('gives a started task a pause and no other place', async () => {
        const page = await show()
        expect(card(page, 'runs').findAll('.board-moves button').map((b) => b.attributes('aria-label'))).toEqual(['Pause runs'])
        await card(page, 'runs').trigger('dragstart')
        await card(page, 'asks').trigger('dragover', { clientY: -1 })
        await card(page, 'asks').trigger('drop')
        expect(posted()).toEqual([])
        // Paused in Jig, it is brought back there.
        expect(card(page, 'jig').attributes('draggable')).toBe('true')
        expect(button(page, 'Pause jig').exists() || button(page, 'Resume jig').exists()).toBe(false)
    })

    it('opens what a task is for and waits for in a window, and keeps the focus there after a change', async () => {
        const page = await show()
        await card(page, 'later').find('.queue-id').trigger('click')
        await nextTick()
        expect(page.find('[role="dialog"]').text()).toContain('Do later.')
        await button(page, 'later no longer waits for a').trigger('click')
        expect(posted()).toEqual([change({ op: 'undepend', task: 'later', on: 'task:a' })])
        vi.mocked(router.post).mock.lastCall![2]!.onSuccess!({} as never)
        await flushPromises()
        expect(document.activeElement).toBe(page.find('[role="dialog"]').element)
    })
})
