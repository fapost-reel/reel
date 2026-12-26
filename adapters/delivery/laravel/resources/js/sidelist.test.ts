import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AppLayout from './components/AppLayout.vue'
import type { Frame } from './types'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
// The shell listens to the whole document.
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
})

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], now: '2026-01-01T12:00:00Z',
}
const show = () => mount(AppLayout, { props: { frame, connection: 'live' }, slots: { default: '<p id="page">The page</p>' }, attachTo: document.body })
type Shell = ReturnType<typeof show>

const runs = (shell: Shell) => shell.find<HTMLButtonElement>('[aria-controls="side-list"]')
const close = (shell: Shell) => shell.findAll<HTMLButtonElement>('#side-list button').find((b) => b.text() === 'Close')!
const opened = (shell: Shell) => shell.find('#side-list').classes('open')
const event = async (target: EventTarget, made: Event) => {
    target.dispatchEvent(made)
    await flushPromises()
}
const press = (target: EventTarget) => event(target, new Event('pointerdown', { bubbles: true }))
const escape = (target: EventTarget = document.activeElement ?? document.body) =>
    event(target, new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
async function open() {
    const shell = show()
    await runs(shell).trigger('click')
    await flushPromises()
    expect(opened(shell)).toBe(true)
    return shell
}

describe('the list on a narrow screen', () => {
    it('takes the focus when opened, as it covers the button that opened it', async () => {
        const shell = await open()
        expect(document.activeElement).toBe(close(shell).element)
    })

    it('is closed by its button, which gives the focus back', async () => {
        const shell = await open()
        await close(shell).trigger('click')
        expect(opened(shell)).toBe(false)
        expect(document.activeElement).toBe(runs(shell).element)
    })

    it('is closed by Escape, which gives the focus back', async () => {
        const shell = await open()
        await escape()
        expect(opened(shell)).toBe(false)
        expect(document.activeElement).toBe(runs(shell).element)
    })

    it('is closed by a press outside, which leaves the focus alone', async () => {
        const shell = await open()
        const focused = document.activeElement
        await press(shell.find('#page').element)
        expect(opened(shell)).toBe(false)
        expect(document.activeElement).toBe(focused)
    })

    it('stays through a press inside', async () => {
        const shell = await open()
        await press(shell.find('#side-list .runs-none').element)
        expect(opened(shell)).toBe(true)
    })

    it('is opened and closed by the Runs button, whose press is not one outside', async () => {
        const shell = await open()
        await press(shell.find('#page').element)
        for (const expected of [true, false]) {
            await press(runs(shell).element.querySelector('svg')!)
            await runs(shell).trigger('click')
            await flushPromises()
            expect(opened(shell)).toBe(expected)
        }
    })

    it('stays when Escape or a press belongs to a window it opened', async () => {
        // The window reads the tasks, which never arrive.
        vi.stubGlobal('fetch', () => new Promise(() => {}))
        const shell = await open()
        await shell.findAll('#side-list button').find((b) => b.text() === 'Run a task')!.trigger('click')
        await flushPromises()
        const window = shell.find('#side-list [role="dialog"]')
        await press(window.find('h2').element)
        expect(opened(shell)).toBe(true)
        await escape()
        expect(shell.find('[role="dialog"]').exists()).toBe(false)
        expect(opened(shell)).toBe(true)
        await escape()
        expect(opened(shell)).toBe(false)
    })

    it('leaves the focus alone while it is closed', async () => {
        const shell = show()
        const page = document.activeElement
        await escape(document.body)
        await press(shell.find('#page').element)
        expect(document.activeElement).toBe(page)
    })

    it('stops listening with the page', async () => {
        const added = [vi.spyOn(window, 'addEventListener'), vi.spyOn(document, 'addEventListener')]
        const removed = [vi.spyOn(window, 'removeEventListener'), vi.spyOn(document, 'removeEventListener')]
        const shell = show()
        const listening = added.map((spy) => spy.mock.calls.filter(([type]) => type === 'keydown' || type === 'pointerdown'))
        // The shell's two, and one of each drop-down in it: the projects and the theme.
        expect(listening.flat()).toHaveLength(4)
        shell.unmount()
        for (const [i, calls] of listening.entries()) {
            for (const [type, listener] of calls) expect(removed[i]).toHaveBeenCalledWith(type, listener)
        }
    })
})
