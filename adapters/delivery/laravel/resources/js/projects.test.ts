import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Rail from './components/Rail.vue'
import Projects from './pages/Projects.vue'
import type { Notice, Overview, RunEntry } from './types'

const live = vi.hoisted(() => ({
    reload: vi.fn(async (_only: string[]) => true),
    followed: undefined as undefined | { project: string; pause?: number; request: () => { only: string[] } },
}))
vi.mock('./socket', () => ({
    frameProps: [], reload: live.reload,
    useLive: (followed: typeof live.followed) => {
        live.followed = followed
        return ref('live')
    },
}))
vi.mock('./switching', () => ({ short: (c: string) => c, useSwitching: () => ({ switching: ref(null), busy: ref(false), refusal: ref(''), press: vi.fn() }) }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() }, usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ error: '', rows: [] }) })))
beforeEach(() => void vi.mocked(router.post).mockReset())

const now = '2026-01-01T12:00:00Z'
const run = (id: string, more: Partial<RunEntry> = {}): RunEntry => ({
    id, task: 'task-' + id, class: 'T1', mode: 'free', status: 'running', need: '', reason: '', evaluation: '', acceptance: '',
    createdAt: now, strip: [], asksMerge: false, script: '', finished: false, ...more,
})
const project = (id: string, more: Partial<Overview> = {}): Overview => ({
    id, name: 'app-' + id, path: '/work/' + id, suspended: '', error: '', going: [], waiting: 0, unread: '', queue: [], ...more,
})
const show = (projects: Overview[], notice: Notice | null = null) => mount(Projects, { props: { projects, notice, now }, attachTo: document.body })
type Page = ReturnType<typeof show>
const card = (page: Page, at = 0) => page.findAll('.project')[at]!
type Card = ReturnType<typeof card>
const links = (of: Card) => of.findAll('a').map((a) => a.text() + ' ' + a.attributes('href'))
/** The three numbers in their order; null where one has no data. */
const numbers = (of: Card) => of.findAll('.project-number').map((n) => (n.find('.nod').exists() ? null : Number(n.find('b').text())))
const queue = (more: { id: string; started?: boolean; finished?: boolean; run?: string }[]) =>
    more.map((i) => ({ started: false, finished: false, run: '', ...i }))

describe('the page of all projects', () => {
    it('has a card for each project, in the order it was sent', () => {
        const page = show([project('a'), project('b', { waiting: 1 })])
        expect(page.findAll('.project h2').map((h) => h.text())).toEqual(['app-a', 'app-b'])
        expect(card(page).text()).toContain('/work/a')
        expect([card(page).classes('needs-you'), card(page, 1).classes('needs-you')]).toEqual([false, true])
    })

    it('says how much waits, is under way and is queued, each with its way in', () => {
        const items = queue([
            { id: 'one', started: true, run: 'r1' }, { id: 'jig', started: true },
            { id: 'two' }, { id: 'three' }, { id: 'old', finished: true },
        ])
        const of = card(show([project('p', { going: [run('r1'), run('r2', { status: 'waiting', need: 'paused' })], queue: items, waiting: 2 })]))
        // Under way: the two runs and the one task Jig has without a run.
        expect(links(of)).toEqual(['Open /projects/p', '2wait for you /projects/p', '3under way /projects/p', '2in the queue /projects/p/queue'])
        expect(of.find('a[aria-label="Open app-p"]').text()).toBe('Open')
        expect(of.findAll('.project-number').map((n) => n.classes('needs-you'))).toEqual([true, false, false])
        // Which tasks these are is on the project's own pages.
        expect(of.text()).not.toContain('task-r1')
    })

    it('says a 0 where there is nothing, and asks for nobody', () => {
        const of = card(show([project('p')]))
        expect(numbers(of)).toEqual([0, 0, 0])
        expect(of.findAll('.project-number').map((n) => [n.classes('none'), n.classes('needs-you')])).toEqual(Array(3).fill([true, false]))
        expect(of.classes('needs-you')).toBe(false)
    })

    it('leads to every run whose script wants the person, however many there are', () => {
        const many = Array.from({ length: 9 }, (_, i) => run('r' + i, { status: 'completed', script: 'failed' }))
        const of = card(show([project('p', { going: [...many, run('quiet')] })]))
        const lines = of.findAll('.project-fault')
        expect(lines).toHaveLength(9)
        expect(lines[8]!.text()).toContain('script failed')
        expect(lines[8]!.find('a').attributes('href')).toBe('/projects/p/runs/r8')
        expect(lines[8]!.find('a').text()).toBe('task-r8')
    })

    it('says why a project cannot be read, with no number, beside one that can', () => {
        const page = show([
            project('gone', { unread: 'The folder /work/gone is not there.', going: [run('r1')], waiting: 1 }),
            project('fine', { queue: queue([{ id: 'a' }]) }),
            project('broken', { error: 'Its runs cannot be read.' }),
        ])
        expect(card(page).find('.project-fault').text()).toBe('The folder /work/gone is not there.')
        // What Jig has under way is in the folder: without it nobody knows how much is.
        expect(numbers(card(page))).toEqual([1, null, null])
        expect(numbers(card(page, 1))).toEqual([0, 0, 1])
        expect(card(page, 2).find('.project-fault').text()).toBe('Its runs cannot be read.')
        expect(numbers(card(page, 2))).toEqual([null, null, 0])
    })

    it('says that an autopilot is suspended', () => {
        expect(card(show([project('p', { suspended: 'Three runs failed.' })])).text()).toContain('Autopilot is suspended')
    })

    it('hears of every project, and reads again when the window gets the focus', () => {
        const page = show([project('p')])
        const only = ['projects', 'notice', 'now']
        expect(live.followed).toMatchObject({ project: '', pause: 1000 })
        expect(live.followed!.request().only).toEqual(only)
        window.dispatchEvent(new Event('focus'))
        expect(live.reload.mock.calls).toEqual([[only]])
        page.unmount()
        window.dispatchEvent(new Event('focus'))
        expect(live.reload).toHaveBeenCalledTimes(1)
    })

    it('says that a message did not go out, with the way to This Mac', () => {
        const page = show([project('p')], { state: 'failed', reason: 'No network.', where: 'app', at: now })
        expect(page.find('.banner').text()).toContain('A Telegram message did not go out.')
        expect(page.find('.banner a').attributes('href')).toBe('/projects/p/machine')
    })

    it('is a press away from every page of a project', () => {
        const home = mount(Rail, { props: { href: '/projects/p' } }).findAll('a')[0]!
        expect([home.attributes('href'), home.attributes('aria-label'), home.attributes('aria-current')]).toEqual(['/', 'All projects', undefined])
    })

    it('leads to connecting a project', () => {
        expect(show([project('p')]).find('.top a[href="/connect"]').text()).toBe('Connect project')
    })
})

describe('disconnecting a project', () => {
    const asking = async () => {
        const page = show([project('p'), project('q')])
        await card(page, 1).find('button[aria-label="Disconnect app-q"]').trigger('click')
        return page
    }
    const dialog = (page: Page) => page.find('[role="dialog"]')
    const button = (page: Page, name: string) => dialog(page).findAll('button').find((b) => b.text() === name)!
    const options = () => vi.mocked(router.post).mock.lastCall![2]!

    it('asks first, and sends nothing until that is confirmed', async () => {
        const page = show([project('p')])
        expect(dialog(page).exists()).toBe(false)
        await card(page).find('button[aria-label="Disconnect app-p"]').trigger('click')
        expect(dialog(page).find('h2').text()).toBe('Disconnect app-p?')
        expect(dialog(page).text()).toContain('The folder and its files stay as they are.')
        expect(dialog(page).text()).toContain('Connect the same folder again, and its tasks and runs are back. The autopilot is then off, Reel asks again whether you trust the project, and a board you allowed needs your yes again.')
        expect(router.post).not.toHaveBeenCalled()
    })

    it.each(['Cancel', 'Close', 'Escape', 'the shade'])('is given up by %s, and nothing is sent', async (how) => {
        const page = await asking()
        if (how === 'Escape') window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
        else if (how === 'the shade') await page.find('.window-shade').trigger('click')
        else await button(page, how).trigger('click')
        await flushPromises()
        expect(dialog(page).exists()).toBe(false)
        expect(router.post).not.toHaveBeenCalled()
    })

    it('sends it for that project once, and closes after success', async () => {
        const page = await asking()
        await button(page, 'Disconnect').trigger('click')
        expect(button(page, 'Disconnecting').attributes('disabled')).toBeDefined()
        await button(page, 'Disconnecting').trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/q/disconnect', {}]])
        options().onSuccess!({} as never)
        options().onFinish!({} as never)
        await flushPromises()
        expect(dialog(page).exists()).toBe(false)
    })

    it('says a refusal in the window, which stays open, and not the next time', async () => {
        const page = await asking()
        await button(page, 'Disconnect').trigger('click')
        options().onError!({ action: 'A run of it is under way.' })
        options().onFinish!({} as never)
        await flushPromises()
        expect(dialog(page).find('[role="alert"]').text()).toBe('A run of it is under way.')
        expect(button(page, 'Disconnect').attributes('disabled')).toBeUndefined()
        await button(page, 'Cancel').trigger('click')
        await card(page).find('button[aria-label="Disconnect app-p"]').trigger('click')
        expect(dialog(page).find('[role="alert"]').exists()).toBe(false)
    })
})
