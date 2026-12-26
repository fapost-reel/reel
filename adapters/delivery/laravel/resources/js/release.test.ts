import { router } from '@inertiajs/vue3'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref, type Ref } from 'vue'
import answered from './release.fixture.json?raw'
import type { Read, Task } from './release'
import Release from './pages/Release.vue'
import Rail from './components/Rail.vue'
import type { Forge } from './types'

const server = vi.hoisted(() => ({ ask: vi.fn(), connection: undefined as unknown as Ref<string> }))
vi.mock('./socket', () => ({ frameProps: ['now'], useLive: () => server.connection }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask }))
vi.mock('@inertiajs/vue3', async (original) => ({ ...(await original<typeof import('@inertiajs/vue3')>()), router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
/** Answers the last write as the daemon does: with a refusal, or with none. */
async function answered_(refusal = '') {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (refusal) options.onError!({ action: refusal })
    else await options.onSuccess?.({} as never)
    await options.onFinish?.({} as never)
    await flushPromises()
}

// The handler's own answer: a Go test holds the file to it.
const fixture = () => JSON.parse(answered) as Read
let answer: Read
beforeEach(() => {
    answer = fixture()
    server.connection = ref('live')
    server.ask.mockReset().mockImplementation(async () => structuredClone(answer))
    vi.mocked(router.post).mockReset()
})

const frame = {
    projects: [], project: { id: 'p', name: 'shop', path: '/shop' }, autopilot: { position: 'free' as const, suspended: '', reach: 'merge' as const },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-25T09:05:00Z',
}
const layout = { template: '<div><slot name="title" /><slot /><slot name="dock" /></div>' }
async function show(forge?: Forge) {
    const page = mount(Release, { props: { ...frame, forge }, attachTo: document.body, global: { stubs: { AppLayout: layout } } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const section = (page: Page, head: string) => page.findAll('section').find((s) => s.find('h2').text().startsWith(head))!
const rows = (page: Page, head: string) => section(page, head).findAll('.rel-row')
const said = (row: ReturnType<typeof rows>[number]) =>
    ['.what b', '.what code, .what .c3', '.status', '.why'].map((at) => row.find(at).text())
const queued = (id: string, more: Partial<Task> = {}): Task =>
    ({ id, title: 'Task ' + id, priority: '4', place: 1, queued: true, started: false, hold: '', run: '', mode: '', after: [], state: '', ...more })

describe('the release page', () => {
    it('says which release was last, what is merged since, and what the release waits for', async () => {
        const page = await show()
        expect(page.find('h1').text()).toBe('Release')
        expect(page.find('.rel-head h2').text()).toBe('The release after 0.1.0')
        expect(page.find('.rel-head p').text()).toBe('The last release is 0.1.0, tagged v0.1.0 on 26 Dec. What is merged goes in by itself. Planned as release-notes-2026-12-30.')
        expect(section(page, 'Waits for').find('h2').text()).toBe('Waits for 1 of 2')
        expect(said(rows(page, 'Waits for')[0]!)).toEqual(['Connect a project', 'connect-a-project', 'In the queue', 'Second in the queue, P5'])
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since 0.1.0 2')
        expect(said(rows(page, 'Already in')[0]!)).toEqual(['Lead a project <b>by conversation</b>', 'project-conversations', 'Merged', 'Pull request #' + 141])
        expect(rows(page, 'Already in')[0]!.find('.n').text()).toBe('30 Dec')
        expect(said(rows(page, 'Already in')[1]!)).toEqual(['Pushed as it is', 'no task', 'Merged', ''])
        expect(section(page, 'In the queue').find('h2').text()).toBe('In the queue 2 The order is set on the page Queue.')
        expect(said(rows(page, 'In the queue')[0]!)).toEqual(['Conversations go on', 'conversations-live-on', 'Running', 'Autopilot, P5'])
        expect(said(rows(page, 'In the queue')[1]!)).toEqual(['Say what Reel cannot carry', 'what-reel-cannot-carry', 'In the queue', 'Waits for connect-a-project'])
        expect(page.findAll('button').map((b) => b.attributes('aria-label')).filter(Boolean)).toEqual(
            ['connect-a-project', 'project-conversations', 'conversations-live-on', 'what-reel-cannot-carry'].map((id) => 'Copy the id ' + id))
        expect(asked()).toEqual(['/projects/p/release/read'])
    })

    it('words every way a task stands', async () => {
        answer.plan!.chosen = 2
        answer.plan!.others = ['release-notes-2027-01-02']
        answer.plan!.waits = [
            queued('gone', { state: 'broken', queued: false, title: '' }),
            queued('asks', { state: 'waiting', hold: 'stopped', started: true, run: 'r', mode: 'stops' }),
        ]
        answer.queue = [
            queued('jig', { started: true, hold: 'in_progress' }),
            queued('held', { started: true, hold: 'paused', run: 'r', mode: 'manual', priority: '-' }),
            queued('free', { priority: '-' }),
        ]
        const page = await show()
        expect(section(page, 'Waits for').find('h2').text()).toBe('Waits for 2 chosen')
        expect(said(rows(page, 'Waits for')[0]!)).toEqual(['gone', 'gone', 'Closed without a merge', 'It was given up or is gone'])
        expect(said(rows(page, 'Waits for')[1]!)).toEqual(['Task asks', 'asks', 'Waiting for you', 'Autopilot, P4'])
        expect(rows(page, 'In the queue').map((r) => said(r).slice(2))).toEqual([['Under way', 'In Jig, P4'], ['Paused', 'Manual'], ['In the queue', '']])
        expect(page.text()).toContain('More than one release task is queued: also release-notes-2027-01-02.')
    })

    it('folds a long list until asked', async () => {
        answer.changes = Array.from({ length: 8 }, (_, i) => ({ ...answer.changes[1]!, commit: String(i), title: 'Change ' + i }))
        answer.queue = Array.from({ length: 4 }, (_, i) => queued('q' + i))
        const page = await show()
        expect(rows(page, 'Already in')).toHaveLength(5)
        expect(rows(page, 'In the queue')).toHaveLength(3)
        await button(page, 'Show 3 more').trigger('click')
        await button(page, 'Show 1 more').trigger('click')
        expect(rows(page, 'Already in')).toHaveLength(8)
        expect(rows(page, 'In the queue')).toHaveLength(4)
    })

    it('says that there is no release yet, and that the branch does not tell what a release described', async () => {
        answer = { ...answer, tag: null, released: '', described: false, plan: null }
        let page = await show()
        expect(page.find('.rel-head h2').text()).toBe('The first release')
        expect(page.find('.rel-head p').text()).toBe('The project has no release yet: no tag names a number. The notes of a first release tell what the project does, not every pull request.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the first commit 2')
        expect(section(page, 'Waits for').find('h2').text()).toBe('Waits for nothing chosen')

        answer = { ...fixture(), tag: null, described: false, plan: null }
        page = await show()
        expect(page.find('.rel-head h2').text()).toBe('The next release')
        expect(page.find('.rel-head p').text()).toBe('No tag names the number of the last release, which came with commit 1111111. What is merged goes in by itself. What was merged between its notes and the release is not known.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the last release 2')
    })

    it('picks no release among tags of several prefixes until the person says which', async () => {
        const all = fixture()
        answer = { ...answer, tag: null, released: '', prefixes: ['', 'web-'], changes: [], plan: null }
        const page = await show()
        expect(page.find('.rel-head p').text()).toBe('Which tags are this project’s releases?')
        expect(page.findAll('.rel-head button').map((b) => [b.text(), b.attributes('aria-pressed')])).toEqual([['No prefix', 'false'], ['web-', 'false']])
        expect(section(page, 'Already in')).toBeUndefined()

        answer = { ...all, prefixes: ['', 'web-'] }
        // Until the answer is there, what is on the page is the reading without a choice.
        let late!: (read: Read) => void
        server.ask.mockImplementationOnce(() => new Promise((resolve) => (late = resolve)))
        await button(page, 'No prefix').trigger('click')
        expect(page.text()).toContain('Which tags are this project’s releases?')
        expect(page.text()).not.toContain('no release yet')
        expect(section(page, 'Already in')).toBeUndefined()
        await button(page, 'web-').trigger('click')
        await flushPromises()
        // The answer of the choice before comes late and is not taken.
        late({ ...all, changes: [] })
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/release/read?prefix=web-')
        expect(button(page, 'web-').attributes('aria-pressed')).toBe('true')
        expect(rows(page, 'Already in')).toHaveLength(2)
        await page.setProps({ now: '2026-12-25T09:06:00Z' })
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/release/read?prefix=web-&live=1')
        await button(page, 'No prefix').trigger('click')
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/release/read?prefix=')
    })

    it('says that the last release is merged and not tagged', async () => {
        answer = { ...answer, untagged: true, plan: null }
        const page = await show()
        expect(page.find('.rel-head h2').text()).toBe('The next release')
        expect(page.find('.rel-head p').text()).toContain('The last release is merged, as commit 1111111, and not tagged yet; the last tag is v0.1.0. What is merged goes in by itself.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the last release 2')
    })

    it('never takes a branch that was not read for one with nothing in it', async () => {
        answer = { ...answer, why: 'The forge was not reached.', commit: '', tag: null, released: '', changes: [] }
        let page = await show()
        expect(page.find('.banner').text()).toContain('The main branch was not read. The forge was not reached.')
        expect(page.find('.rel-head').exists()).toBe(false)
        expect(section(page, 'Already in')).toBeUndefined()
        expect(rows(page, 'In the queue')).toHaveLength(2)

        answer = { ...fixture(), stale: true, why: 'The forge was not reached.' }
        page = await show()
        expect(page.find('.banner').text()).toContain('This is the main branch as it was last seen. The forge was not reached.')
        expect(rows(page, 'Already in')).toHaveLength(2)

        answer = { ...fixture(), error: 'Runs need macOS.' }
        page = await show()
        expect(page.find('[role="alert"]').text()).toContain('Runs need macOS.')
    })

    it('reads the tasks alone at a live message, and names requests as the forge does', async () => {
        const gitlab: Forge = { service: 'GitLab', request: 'merge request', tool: 'glab' }
        const page = await show(gitlab)
        expect(page.text()).toContain('Merge request !141')
        expect(page.text()).not.toContain('Pull request')
        answer.queue = []
        await page.setProps({ now: '2026-12-25T09:06:00Z' })
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/release/read?live=1')
        expect(page.text()).toContain('The queue holds nothing else.')
        // What the handler says of the forge at a live message is what the page says.
        answer = { ...fixture(), stale: true, why: 'The forge was not reached.' }
        await page.setProps({ now: '2026-12-25T09:07:00Z' })
        await flushPromises()
        expect(page.find('.banner').text()).toContain('as it was last seen. The forge was not reached.')
    })

    /** The buttons that write, and those of them that are blue. */
    const acts = (page: Page) => page.findAll('button.btn').filter((b) => !b.attributes('aria-label')).map((b) => b.text()).filter((name) => !name.startsWith('Show '))
    const blue = (page: Page) => page.findAll('button.primary').map((b) => b.text())
    const bar = (page: Page) => page.find('.rel-bar p').text()
    const base = '/projects/p/release'

    it('plans a release where the branch was not read', async () => {
        answer = { ...answer, commit: '', released: '', tag: null, why: 'At the level Commit Reel asks the forge nothing.', changes: [], plan: null, next: 'release-notes-2026-12-30' }
        const page = await show()
        expect(acts(page)).toContain('Plan the release')
    })

    it('plans a release with what is chosen on the page', async () => {
        answer.plan = null
        answer.next = 'release-notes-2026-12-30'
        const page = await show()
        expect(section(page, 'Waits for').find('h2').text()).toBe('Waits for nothing chosen')
        expect(section(page, 'Waits for').text()).toContain('Add tasks from the queue below, or plan the release with what is merged.')
        expect(bar(page)).toBe('Planning files one task, release-notes-2026-12-30. The autopilot never takes it.')
        expect(acts(page)).toEqual(['Add', 'Add', 'Plan the release'])
        expect(blue(page)).toEqual(['Plan the release'])

        await button(page, 'Add').trigger('click')
        expect(rows(page, 'Waits for').map((r) => said(r)[1])).toEqual(['conversations-live-on'])
        expect(rows(page, 'In the queue')).toHaveLength(1)
        expect(bar(page)).toBe('1 task chosen. Planning files one task, release-notes-2026-12-30, that waits for it in the queue.')
        await button(page, 'Add').trigger('click')
        expect(bar(page)).toBe('2 tasks chosen. Planning files one task, release-notes-2026-12-30, that waits for them in the queue.')
        await button(page, 'Take out').trigger('click')
        expect(posted()).toEqual([])
        await button(page, 'Plan the release').trigger('click')
        expect(posted()).toEqual([[base + '/plan', { tasks: ['what-reel-cannot-carry'] }]])
        await answered_('A release is planned already, as x. Reload the page.')
        expect(page.find('.rel-bar [role="alert"]').text()).toBe('A release is planned already, as x. Reload the page.')
    })

    it('adds to and takes out of a planned release, and says what it waits for', async () => {
        const page = await show()
        expect(bar(page)).toBe('The release waits for connect-a-project. Take it out to release without it.')
        expect(acts(page)).toEqual(['Take out', 'Add', 'Add', 'Drop the plan'])
        expect(blue(page)).toEqual([])
        await button(page, 'Take out').trigger('click')
        expect(posted().at(-1)).toEqual([base + '/wait', { task: 'connect-a-project', wait: false, revision: 7 }])
        const before = asked().length
        await answered_()
        expect(asked().length).toBe(before + 1)
        await button(page, 'Add').trigger('click')
        expect(posted().at(-1)).toEqual([base + '/wait', { task: 'conversations-live-on', wait: true, revision: 7 }])
        await answered_('Nothing was changed: the queue moved.')
        expect(rows(page, 'In the queue')[0]!.find('[role="alert"]').text()).toBe('Nothing was changed: the queue moved.')
        expect(page.findAll('[role="alert"]')).toHaveLength(1)

        answer.plan!.waits = [queued('x', { state: 'not_started' }), queued('y', { state: 'broken' })]
        await page.setProps({ now: '2026-12-25T09:06:00Z' })
        await flushPromises()
        expect(bar(page)).toBe('The release waits for x and y. Take them out to release without them.')
    })

    it('asks before it drops a plan, and only once everything is in says so', async () => {
        answer.plan!.waits = []
        const page = await show()
        expect(bar(page)).toBe('Everything is in.')
        expect(blue(page)).toEqual([])
        await button(page, 'Drop the plan').trigger('click')
        expect(posted()).toEqual([])
        expect(page.find('.rel-bar').text()).toContain('Drop release-notes-2026-12-30? It is given up in Jig and leaves the queue.')
        expect(acts(page).slice(-2)).toEqual(['Drop the plan', 'Keep it'])
        await button(page, 'Keep it').trigger('click')
        expect(page.find('.rel-bar').text()).not.toContain('given up')
        await button(page, 'Drop the plan').trigger('click')
        await button(page, 'Drop the plan').trigger('click')
        expect(posted()).toEqual([[base + '/drop', { task: 'release-notes-2026-12-30', revision: 7 }]])
    })

    it('offers nothing to change on a release that is under way, and only a drop for one left out of the queue', async () => {
        answer.plan!.started = true
        const page = await show()
        expect(bar(page)).toBe('release-notes-2026-12-30 was started in Jig: finish it there.')
        expect(acts(page)).toEqual([])

        answer.plan = { task: 'release-notes-2026-12-30', chosen: 0, waits: [], others: [], started: false, left: true }
        await page.setProps({ now: '2026-12-25T09:06:00Z' })
        await flushPromises()
        expect(bar(page)).toBe('release-notes-2026-12-30 is out of the queue and not given up in Jig. Drop the plan to finish.')
        expect(acts(page)).toEqual(['Drop the plan'])
        expect(section(page, 'Waits for')).toBeUndefined()
    })

    it('stands in the rail after the queue', () => {
        const rail = mount(Rail, { props: { href: '/projects/p', section: 'release' }, global: { stubs: { Link: { template: '<a><slot /></a>' } } } })
        const names = rail.findAll('a').map((a) => a.attributes('aria-label'))
        expect(names.slice(4, 7)).toEqual(['Queue', 'Release', 'Specs'])
        expect(rail.find('[aria-current="page"]').attributes('aria-label')).toBe('Release')
    })
})

function asked() {
    return server.ask.mock.calls.map((c) => c[0] as string)
}
