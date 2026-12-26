import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Rail from './components/Rail.vue'
import Projects from './pages/Projects.vue'
import Waiting from './pages/Waiting.vue'
import type { Notice, Overview, RunEntry, Wait, WaitingItem } from './types'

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

const now = '2026-01-01T12:00:00Z'
const run = (id: string, more: Partial<RunEntry> = {}): RunEntry => ({
    id, task: 'task-' + id, class: 'T1', mode: 'free', status: 'running', need: '', reason: '', evaluation: '', acceptance: '',
    createdAt: now, strip: [], asksMerge: false, script: '', finished: false, ...more,
})
const project = (id: string, more: Partial<Overview> = {}): Overview => ({
    id, name: 'app-' + id, path: '/work/' + id, suspended: '', error: '', going: [], waiting: 0, unread: '', queue: [], next: '', ...more,
})
const wait = (kind: Wait['kind'], more: Partial<Wait> = {}): Wait => ({
    project: 'p', name: 'app-p', kind, run: 'r1', task: 'small', need: '', stage: '', at: '2026-01-01T11:00:00Z', proposal: null, ...more,
})
const show = (projects: Overview[], waits: Wait[] = [], notice: Notice | null = null) => mount(Projects, { props: { projects, waits, notice, now } })
type Page = ReturnType<typeof show>
const row = (page: Page, at = 0) => page.findAll('.all-project')[at]!
const links = (of: ReturnType<typeof row>) => of.findAll('a').map((a) => a.text() + ' ' + a.attributes('href'))

describe('the page of all projects', () => {
    it.each([
        ['a design', wait('gate', { need: 'gate' }), 'design to approve', '/projects/p/runs/r1'],
        ['a stop', wait('stop', { need: 'attempts', stage: 'review' }), 'attempts · review', '/projects/p/runs/r1'],
        ['a question', wait('question', { need: 'question', stage: 'analyze' }), 'question · analyze', '/projects/p/waiting#waits-r1'],
        ['a sending', wait('send', { need: 'send' }), 'send', '/projects/p/waiting#waits-r1'],
        ['a merge', wait('merge'), 'merge', '/projects/p/waiting#waits-r1'],
        ['a proposal', wait('proposal', { proposal: { id: 7, kind: 'cancel_run', task: 'small', position: '' } }), 'proposed by an agent', '/projects/p/waiting#proposal-7'],
    ])('leads from %s to the page that decides it', (_, item, said, href) => {
        const line = show([project('p')], [item]).find('.all-wait')
        expect(line.find('a').attributes('href')).toBe(href)
        expect(line.text()).toContain('app-p')
        expect(line.text()).toContain('small')
        expect(line.find('.all-what').text()).toBe(said)
        expect(line.find('.all-age').text()).toBe('1h')
    })

    it('leads to an item that is there on "Waiting for you"', () => {
        const item: WaitingItem = {
            kind: 'send', run: 'r1', task: 'small', class: 'T1', need: 'send', reason: '', stage: '', node: 'n', stop: 1, at: now,
            questions: [], unreadable: '', asked: null, proposals: [],
        }
        const page = mount(Waiting, {
            props: {
                projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
                runs: [], decided: [], decidedCount: 0, now, list: { important: [], rest: [item], outdated: [], decided: [] },
            },
            global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, SendPreview: true } },
        })
        expect(page.find('#waits-r1').text()).toContain('small')
    })

    it('puts what waits before the projects, in the order it was sent', () => {
        const page = show([project('a'), project('b')], [wait('gate', { task: 'first' }), wait('stop', { task: 'second', run: 'r2' })])
        expect(page.findAll('h2').map((h) => h.text())).toEqual(['Waiting for you 2', 'Projects 2'])
        expect(page.findAll('.all-wait b, .all-wait .all-link').map((b) => b.text())).toEqual(['first', 'second'])
        expect(page.find('.all-none').exists()).toBe(false)
        expect(page.findAll('button').every((b) => b.attributes('aria-label')?.startsWith('Copy the id'))).toBe(true)
    })

    it('says that nothing waits, and only of what it could read', () => {
        expect(show([project('a')]).find('.all-none').text()).toBe('Nothing waits for you.')
        expect(show([project('a', { error: 'Its runs cannot be read.' })]).find('.all-none').text()).toBe('Nothing waits for you in the projects that can be read.')
    })

    it('says what goes on, what is queued and how much waits, each with its way in', () => {
        const queue = [
            { id: 'one', started: true, finished: false, run: 'r1' }, { id: 'jig', started: true, finished: false, run: '' },
            { id: 'two', started: false, finished: false, run: '' }, { id: 'three', started: false, finished: false, run: '' },
            { id: 'old', started: false, finished: true, run: '' },
        ]
        const of = row(show([project('p', { going: [run('r1'), run('r2', { status: 'waiting', need: 'paused' })], queue, next: 'two', waiting: 2 })]))
        expect(links(of)).toEqual([
            'app-p /projects/p', 'task-r1 /projects/p/runs/r1', 'task-r2 /projects/p/runs/r2', '2 in the queue /projects/p/queue', '2 wait for you /projects/p/waiting',
        ])
        expect(of.text()).toContain('1 under way in Jig')
        expect(of.text()).toContain('Next: two')
        expect(of.findAll('.all-going .status').map((s) => s.text())).toEqual(['Running', 'Paused'])
    })

    it('says when there is nothing, without a 0', () => {
        const of = row(show([project('p')]))
        expect(of.text()).toContain('Nothing under way')
        expect(of.text()).toContain('Nothing in the queue')
        expect(of.text()).not.toContain('0')
        expect(of.text()).not.toContain('for you')
    })

    it('cuts a long list, but never a script that wants the person', () => {
        const many = Array.from({ length: 9 }, (_, i) => run('r' + i, i === 8 ? { status: 'completed', script: 'failed' } : {}))
        const of = row(show([project('p', { going: many })]))
        const lines = of.findAll('.all-going li').map((l) => l.text())
        expect(lines).toHaveLength(6)
        expect(lines[0]).toContain('task-r8')
        expect(lines[0]).toContain('script failed')
        expect(lines.at(-1)).toBe('and 4 more')
        // Nor does what only waits for its pull request push out what runs.
        const sent = [...many.slice(0, 7).map((r) => ({ ...r, status: 'completed' })), run('busy')]
        expect(row(show([project('p', { going: sent })])).findAll('.all-going li')[0]!.text()).toContain('task-busy')
        const marked = many.map((r) => ({ ...r, script: 'waits' as const }))
        expect(row(show([project('p', { going: marked })])).findAll('.all-going li')).toHaveLength(9)
    })

    it('says why a project cannot be read, with no number, beside one that can', () => {
        const page = show([project('gone', { unread: 'The folder /work/gone is not there.', going: [run('r1')], waiting: 1 }), project('fine', { queue: [{ id: 'a', started: false, finished: false, run: '' }] })])
        expect(row(page).find('.all-queue').text()).toBe('The folder /work/gone is not there.')
        expect(links(row(page))).toContain('task-r1 /projects/gone/runs/r1')
        expect(row(page).find('.all-going .copy-id').exists()).toBe(true)
        expect(links(row(page, 1))).toContain('1 in the queue /projects/fine/queue')
        // What Jig has under way is in the folder: without it nobody knows that nothing is.
        expect(row(show([project('gone', { unread: 'The folder is not there.' })])).text()).not.toContain('Nothing under way')
        expect(row(show([project('p', { error: 'Its runs cannot be read.' })])).find('.all-going').text()).toBe('Its runs cannot be read.')
    })

    it('says that an autopilot is suspended', () => {
        expect(row(show([project('p', { suspended: 'Three runs failed.' })])).text()).toContain('Autopilot is suspended')
    })

    it('hears of every project, and reads again when the window gets the focus', () => {
        const page = show([project('p')])
        const only = ['projects', 'waits', 'notice', 'now']
        expect(live.followed).toMatchObject({ project: '', pause: 1000 })
        expect(live.followed!.request().only).toEqual(only)
        window.dispatchEvent(new Event('focus'))
        expect(live.reload.mock.calls).toEqual([[only]])
        page.unmount()
        window.dispatchEvent(new Event('focus'))
        expect(live.reload).toHaveBeenCalledTimes(1)
    })

    it('says that a message did not go out, with the way to This Mac', () => {
        const page = show([project('p')], [], { state: 'failed', reason: 'No network.', where: 'app', at: now })
        expect(page.find('.banner').text()).toContain('A Telegram message did not go out.')
        expect(page.find('.banner a').attributes('href')).toBe('/projects/p/machine')
    })

    it('is a press away from every page of a project', () => {
        const home = mount(Rail, { props: { href: '/projects/p' } }).findAll('a')[0]!
        expect([home.attributes('href'), home.attributes('aria-label'), home.attributes('aria-current')]).toEqual(['/', 'All projects', undefined])
    })
})
