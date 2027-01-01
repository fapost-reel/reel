import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Queue from './pages/Queue.vue'
import { choices, sections, step } from './queue'
import type { Frame, Queue as Read, QueueItem, QueueWait } from './types'

const reload = vi.hoisted(() => vi.fn(async (_only: string[]) => true))
vi.mock('./socket', () => ({
    frameProps: ['runs'], reload, useLive: () => ref('live'), choose: (visit: (done: () => void) => void) => visit(() => {}),
}))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    // These are about the list; the board, which stands first, has tests of its own.
    localStorage.setItem('reel.queue.board', 'no')
    // The page asks what holds a start; here nothing answers.
    vi.stubGlobal('fetch', () => new Promise(() => {}))
    vi.mocked(router.post).mockReset()
    reload.mockClear()
    document.body.innerHTML = ''
})

const item = (id: string, priority: string, more: Partial<QueueItem> = {}): QueueItem => ({
    id, title: 'The ' + id, goal: 'Do ' + id + '.', class: 'T1', level: '-', priority, hold: '', why: '', started: false,
    finished: false, pauseAsked: false, run: '', mode: '', waits: [], ...more,
})
const wait = (on: string, more: Partial<QueueWait> = {}): QueueWait => ({ ref: 'task:x', on: 'task:' + on, state: 'not_started', stop: '', reason: 'it needs ' + on, ...more })
const queue = (items: QueueItem[], more: Partial<Read> = {}): Read => ({
    error: '', revision: 7, items, next: '', reason: '', blocked: [], alone: [], notQueued: 0, ...more,
})
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'merge' },
    runs: [], now: '2026-01-01T12:00:00Z',
}
const show = (read: Read, more: Partial<Frame> = {}) =>
    mount(Queue, { props: { ...frame, ...more, queue: read }, attachTo: document.body, global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
type Page = ReturnType<typeof show>

const row = (page: VueWrapper, id: string) => page.find('[data-task="' + id + '"]')
const button = (page: VueWrapper, label: string) => page.find<HTMLButtonElement>('button[aria-label="' + label + '"]')
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const last = () => vi.mocked(router.post).mock.lastCall![1] as unknown as Record<string, unknown>
const waitFor = (page: VueWrapper) => page.find('[aria-label="Task to wait for"]')
/** Opens the list of tasks to wait for and presses the one of this id, which stands before its title. */
async function choose(page: VueWrapper, id: string) {
    await waitFor(page).trigger('click')
    await page.findAll('[role="option"]').find((o) => o.find('span').element.firstChild!.textContent!.trim() === id)!.trigger('click')
}
async function answer(page: Page, read?: Read, errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (read) await page.setProps({ queue: read })
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}

const usual = () => queue([
    item('run', '1', { started: true, run: 'r1', mode: 'free', hold: 'in_progress' }),
    item('a', '1'),
    item('b', '2'),
    item('c', '2'),
    item('g', '2', { level: 'epic:gifts', hold: 'epic' }),
    item('h', '3', { level: 'epic:gifts', hold: 'epic' }),
], { next: 'a' })

describe('a move on the queue page', () => {
    it('steps within a group, over its edge and into an empty one, with the priority when it changes', () => {
        const all = sections(usual().items)
        const of = (id: string) => usual().items.find((i) => i.id === id)!
        expect(all.map((s) => s.title)).toEqual(['P0', 'P1', 'P2', 'P3', 'P4', 'P5', 'Epic gifts'])
        expect(step(all, of('b'), 1)).toEqual({ place: 'after', anchor: 'c' })
        expect(step(all, of('c'), -1)).toEqual({ place: 'before', anchor: 'b' })
        // Over the edge: the near end of the next group.
        expect(step(all, of('b'), -1)).toEqual({ place: 'after', anchor: 'a', priority: 1 })
        // Into an empty one.
        expect(step(all, of('a'), -1)).toEqual({ place: 'bottom', priority: 0 })
        expect(step(all, of('c'), 1)).toEqual({ place: 'top', priority: 3 })
        // No group of no priority without a task of none.
        expect(step(sections([item('z', '5')]), item('z', '5'), 1)).toBeUndefined()
        expect(step(sections([item('z', '5'), item('n', '-')]), item('z', '5'), 1)).toEqual({ place: 'before', anchor: 'n', priority: -1 })
    })

    it('keeps a task of an epic among its own, and gives it the priority of the one it passes', () => {
        const all = sections(usual().items)
        const of = (id: string) => usual().items.find((i) => i.id === id)!
        expect(step(all, of('g'), -1)).toBeUndefined()
        expect(step(all, of('g'), 1)).toEqual({ place: 'after', anchor: 'h', priority: 3 })
        expect(step(all, of('h'), 1)).toBeUndefined()
    })

    it('is sent once with the revision that was read, keeps the focus and says the new place', async () => {
        const page = show(usual())
        await button(page, 'Move b up').trigger('click')
        await button(page, 'Move b up').trigger('click')
        expect(posted()).toEqual([['/projects/p/queue/change', { op: 'move', task: 'b', place: 'after', anchor: 'a', priority: 1, revision: 7 }]])
        const moved = usual()
        moved.items = [moved.items[0], moved.items[1], { ...moved.items[2], priority: '1' }, ...moved.items.slice(3)]
        await answer(page, { ...moved, revision: 8 })
        expect(document.activeElement).toBe(button(page, 'Move b up').element)
        expect(page.find('[role="status"].sr').text()).toBe('b is now 2 of 2 in P1, it was in P2.')
    })

    it('keeps the focus down over a group edge, where the old row is still there for a moment', async () => {
        const page = mount(Queue, {
            props: { ...frame, queue: usual() }, attachTo: document.body,
            global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, TransitionGroup: false } },
        })
        await button(page, 'Move a down').trigger('click')
        const moved = usual()
        moved.items = [moved.items[0], { ...moved.items[1], priority: '2' }, ...moved.items.slice(2)]
        await answer(page, { ...moved, revision: 8 })
        await new Promise((done) => setTimeout(done, 100))
        expect(document.activeElement?.getAttribute('aria-label')).toBe('Move a down')
    })

    it('sends nothing past the first place and says so', async () => {
        const page = show(queue([item('a', '0')]))
        await button(page, 'Move a up').trigger('click')
        expect(posted()).toEqual([])
        expect(button(page, 'Move a up').attributes('aria-disabled')).toBe('true')
        expect(page.find('[role="status"].sr').text()).toBe('a is already first.')
    })

    it('by dragging puts a task beside another and into a group, held by its id', async () => {
        const page = show(usual())
        const grip = () => row(page, 'c').find('.grip')
        await grip().trigger('dragstart')
        await page.find('#q-0').trigger('dragover')
        await page.find('#q-0').trigger('drop')
        expect(last()).toEqual({ op: 'move', task: 'c', place: 'top', priority: 0, revision: 7 })
        await answer(page)
        await grip().trigger('dragstart')
        // A reload while it is dragged draws the rows anew.
        await page.setProps({ queue: { ...usual(), revision: 9 } })
        await row(page, 'a').trigger('dragover', { clientY: -1 })
        await row(page, 'a').trigger('drop')
        expect(last()).toEqual({ op: 'move', task: 'c', place: 'before', anchor: 'a', priority: 1, revision: 9 })
    })

    it('shows no place to drop in the room between two groups, which takes nothing', async () => {
        const page = show(usual())
        await row(page, 'c').find('.grip').trigger('dragstart')
        await row(page, 'a').trigger('dragover', { clientY: -1 })
        expect(row(page, 'a').classes()).toContain('above')
        await page.find('.queue').trigger('dragover')
        expect(row(page, 'a').classes()).not.toContain('above')
    })

    it('by dragging stays within an epic', async () => {
        const page = show(usual())
        await row(page, 'g').find('.grip').trigger('dragstart')
        await row(page, 'a').trigger('dragover')
        await row(page, 'a').trigger('drop')
        await row(page, 'g').find('.grip').trigger('dragstart')
        await page.find('#q-0').trigger('drop')
        expect(posted()).toEqual([])
    })
})

describe('the sections of the queue page', () => {
    it('keeps started tasks apart, without pause or moves, even with a pause asked', () => {
        const page = show(queue([
            item('begun', '2', { started: true, hold: 'not_merged', why: 'its run in Jig ended not merged', pauseAsked: true }),
            item('mine', '2', { started: true, run: 'r2', mode: 'manual', hold: 'stopped' }),
        ]))
        const under = page.find('[aria-labelledby="q-under"]')
        expect(under.findAll('li')).toHaveLength(2)
        expect(under.findAll('button').filter((b) => /Pause|Resume|Move/.test(b.attributes('aria-label') ?? ''))).toEqual([])
        expect(under.text()).toContain('Jig')
        expect(under.text()).toContain('Manual')
        expect(under.find('a').attributes('href')).toBe('/projects/p/runs/r2')
    })

    it('lists finished tasks at the foot alone, and clears them', async () => {
        const read = queue([item('a', '1'), item('old', '2', { finished: true, hold: 'closed' })], { next: 'a', notQueued: 2 })
        const page = show(read)
        expect(row(page, 'old').exists()).toBe(false)
        expect(page.find('.queue-foot').text()).toContain('Finished and still in the queue: old.')
        expect(page.find('.queue-foot').text()).toContain('2 active tasks are not in the queue')
        await page.find('.queue-foot button').trigger('click')
        expect(posted()).toEqual([['/projects/p/queue/prune', { revision: 7 }]])
        await answer(page)
        await page.setProps({ queue: queue([...read.items, item('bad', '2', { hold: 'unreadable', why: 'its state cannot be read: x: no' })]) })
        expect(page.find('.queue-foot').text()).toContain('They can be cleared once bad can be read.')
        expect(page.find('.queue-foot button').exists()).toBe(false)
    })

    it('shows the empty state, and a queue that cannot be read as words', () => {
        expect(show(queue([])).text()).toContain('The queue is empty')
        const page = show(queue([], { error: 'The queue cannot be read: x. Update Reel.' }))
        expect(page.find('[role="alert"]').text()).toContain('cannot be read')
        expect(page.find('[role="alert"]').classes()).not.toContain('queue-refusal')
        expect(page.text()).not.toContain('The queue is empty')
    })
})

describe('the words of the queue page', () => {
    it('name a hotfix, an unreadable task and every wait', () => {
        const page = show(queue([
            item('fix', '0', { started: true, hold: 'in_progress', run: 'r', mode: 'free' }),
            item('bad', '1', { hold: 'unreadable', why: 'its state cannot be read: .ai/workspace/tasks/bad/state: permission denied', title: '' }),
            item('ready', '1'),
            item('e', '2', {
                hold: 'behind',
                waits: [wait('bad', { state: 'unknown', stop: 'unreadable' }), wait('ready'), wait('met', { state: 'finished' })],
            }),
        ], { alone: ['fix'], next: 'ready' }))
        expect(page.text()).toContain('fix is a hotfix and runs alone.')
        expect(row(page, 'ready').text()).toContain('Waits for fix, the hotfix.')
        expect(row(page, 'bad').text()).toContain(
            'Its state cannot be read: .ai/workspace/tasks/bad/state: permission denied. Make the file readable, then reload the page. The other tasks go on.',
        )
        const e = row(page, 'e').find('.queue-why').text()
        expect(e).toContain('Waits for bad, which cannot be read. Why: it needs bad.')
        expect(e).toContain('Waits for ready, which has not started. Why: it needs ready.')
        expect(e).not.toContain('met')
        expect(row(page, 'ready').text()).toContain('Needed by e.')
    })

    it('say why nothing goes next, for each reason', () => {
        const said = (reason: string, blocked: Read['blocked'] = []) =>
            show(queue([item('a', '1', { hold: 'paused', pauseAsked: true })], { reason, blocked })).find('.banner').text()
        expect(said('waiting')).toContain('waits for another')
        expect(said('taken')).toContain('A session of Jig')
        expect(said('in_progress')).toContain('under way')
        expect(said('paused')).toContain('paused')
        expect(said('empty')).toContain('Each says why')
        expect(said('blocked', [{ id: 'bad', kind: 'unreadable' }, { id: 'q', kind: 'stopped' }])).toContain('bad (cannot be read), q (waits for you)')
        expect(said('blocked', [{ id: 'm', kind: 'not_merged' }])).toContain('m (was not merged)')
    })

    it('say that the autopilot is off or suspended instead of promising a turn', () => {
        const next = (position: string, suspended = '') =>
            row(show(usual(), { autopilot: { position: position as Frame['autopilot']['position'], suspended, reach: 'merge' } }), 'a').text()
        expect(next('free')).toContain('takes it when a place is free')
        expect(next('off')).toContain('The autopilot is off')
        expect(next('free', 'login')).toContain('The autopilot is suspended')
    })
})

describe('what the queue page says of a task', () => {
    it('shows a task a session of Jig works on as running', () => {
        const page = show(queue([item('t', '1', { started: true, hold: 'taken', why: 'a session of Jig works on it' })]))
        expect(row(page, 't').text()).toContain('Running')
        expect(row(page, 't').text()).not.toContain('Held')
        expect(row(page, 't').text()).toContain('A session of Jig works on it.')
    })

    it('says a task has no goal only when it is a stub, and else that there is no data, with why', async () => {
        const page = show(queue([item('stub', '1', { goal: '', hold: 'stub' }), item('bare', '1', { goal: '' })]))
        await button(page, 'What stub waits for').trigger('click')
        expect(row(page, 'stub').find('.queue-goal').text()).toBe('It has no goal yet.')
        expect(row(page, 'stub').find('.queue-goal .nod').exists()).toBe(false)
        await button(page, 'What bare waits for').trigger('click')
        expect(row(page, 'bare').find('.queue-goal').text()).toBe('no data')
        expect(row(page, 'bare').find('.queue-goal .nod').attributes('title')).toBe('Its task.md has no goal under "## Goal", or cannot be read')
    })

    it('promises a start only to a task with no waits that nothing holds', async () => {
        const page = show(queue([item('free', '1'), item('held', '1', { hold: 'paused', pauseAsked: true })]))
        const waits = () => page.find('.queue-links > p.c3').text()
        await button(page, 'What free waits for').trigger('click')
        expect(waits()).toBe('Nothing. It can start as soon as its turn comes.')
        await button(page, 'What held waits for').trigger('click')
        expect(waits()).toBe('Nothing.')
    })

    it('words one task outside the queue apart from many', () => {
        const foot = show(queue([item('a', '1')], { notQueued: 1 })).find('.queue-foot').text()
        expect(foot).toContain('1 active task is not in the queue, so the autopilot does not take it.')
    })
})

describe('pause and waits on the queue page', () => {
    it('offers to resume only a task whose pause was asked for', async () => {
        const page = show(queue([
            item('asked', '1', { hold: 'paused', pauseAsked: true }),
            item('injig', '1', { hold: 'paused', why: 'it is paused' }),
        ]))
        expect(button(page, 'Resume asked').exists()).toBe(true)
        expect(button(page, 'Resume injig').exists()).toBe(false)
        expect(button(page, 'Pause injig').exists()).toBe(false)
        expect(row(page, 'injig').text()).toContain('jig task resume injig')
        expect(row(page, 'injig').classes()).toContain('paused')
        await button(page, 'Resume asked').trigger('click')
        expect(last()).toEqual({ op: 'cancel', task: 'asked', revision: 7 })
        await answer(page, queue([item('asked', '1')], { revision: 8 }))
        expect(document.activeElement).toBe(button(page, 'Pause asked').element)
        await button(page, 'Pause asked').trigger('click')
        expect(last()).toEqual({ op: 'request', task: 'asked', revision: 8 })
    })

    it('words a met wait in the open list, and offers no removal of an epic\'s wait', async () => {
        const page = show(queue([item('x', '1', {
            waits: [wait('done', { state: 'finished' }), wait('other'), wait('base', { ref: 'epic:s' })],
        })]))
        expect(row(page, 'x').find('.queue-why').text()).not.toContain('done')
        await button(page, 'What x waits for').trigger('click')
        const open = page.find('.queue-links')
        expect(open.text()).toContain('done')
        expect(open.text()).toContain('which is done')
        expect(open.text()).toContain('comes with its epic')
        expect(button(page, 'x no longer waits for base').exists()).toBe(false)
        await button(page, 'x no longer waits for other').trigger('click')
        expect(last()).toEqual({ op: 'undepend', task: 'x', on: 'task:other', revision: 7 })
    })

    it('offers no wait that would close a circle', () => {
        const items = [
            item('a', '1'),
            item('b', '1', { waits: [wait('a')] }),
            item('c', '1', { waits: [wait('b')] }),
            item('d', '1'),
            item('e', '1'),
        ]
        items[0].waits = [wait('e')]
        expect(choices(items, items[0]).map((i) => i.id)).toEqual(['d'])
    })

    it('keeps the open form and what was typed over a reload, and shows the new order', async () => {
        const page = show(usual())
        await button(page, 'What b waits for').trigger('click')
        await choose(page, 'c')
        await page.find('input[aria-label="Why it waits"]').setValue('it needs c')
        const next = usual()
        next.items = [next.items[0], next.items[1], next.items[3], { ...next.items[2], priority: '3' }, ...next.items.slice(4)]
        await page.setProps({ queue: { ...next, revision: 9 } })
        expect(waitFor(page).text()).toBe('c')
        expect(page.find<HTMLInputElement>('input[aria-label="Why it waits"]').element.value).toBe('it needs c')
        expect(page.find('[aria-labelledby="q-3"]').text()).toContain('The b')
        await button(page, 'Add what b waits for').trigger('click')
        expect(last()).toEqual({ op: 'depend', task: 'b', on: 'c', reason: 'it needs c', revision: 9 })
        await answer(page, undefined, { action: 'They would wait for each other.' })
        expect(page.find('.banner.fails').text()).toContain('wait for each other')
        expect(page.find('.banner.fails').classes()).toContain('queue-refusal')
        expect(page.find<HTMLInputElement>('input[aria-label="Why it waits"]').element.value).toBe('it needs c')
    })

    it('asks for a task and a reason before it sends a wait', async () => {
        const page = show(usual())
        await button(page, 'What b waits for').trigger('click')
        await button(page, 'Add what b waits for').trigger('click')
        expect(page.text()).toContain('Choose the task')
        await choose(page, 'c')
        await button(page, 'Add what b waits for').trigger('click')
        expect(page.text()).toContain('Say why it waits')
        expect(posted()).toEqual([])
    })

    it('reads the queue again when the window gets the focus back, until it is left', () => {
        const page = show(usual())
        window.dispatchEvent(new Event('focus'))
        expect(reload.mock.calls).toEqual([[['queue']]])
        page.unmount()
        window.dispatchEvent(new Event('focus'))
        expect(reload.mock.calls).toHaveLength(1)
    })
})
