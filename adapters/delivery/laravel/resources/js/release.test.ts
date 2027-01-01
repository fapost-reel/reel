import { router } from '@inertiajs/vue3'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref, type Ref } from 'vue'
import answered from './release.fixture.json?raw'
import underWay from './release-run.fixture.json?raw'
import type { Choice, Read, ReleaseRun, Start, Task } from './release'
import Release from './pages/Release.vue'
import Rail from './components/Rail.vue'
import type { FileChange, Forge, Preview } from './types'

// What a press would meet is asked apart from the readings, which a test counts.
const server = vi.hoisted(() => ({ ask: vi.fn(), start: vi.fn(), rules: vi.fn(), connection: undefined as unknown as Ref<string> }))
vi.mock('./socket', () => ({ frameProps: ['now'], useLive: () => server.connection }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: (path: string) => (path.includes('/release/start') ? server.start(path) : path.includes('/release/rules') ? server.rules(path) : server.ask(path)) }))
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
let starting: Start
beforeEach(() => {
    answer = fixture()
    starting = { why: '', settings: false, found: false, choices: [] }
    server.start.mockReset().mockImplementation(async () => structuredClone(starting))
    server.rules.mockReset()
    server.connection = ref('live')
    server.ask.mockReset().mockImplementation(async () => structuredClone(answer))
    vi.mocked(router.post).mockReset()
})

const frame = {
    projects: [], project: { id: 'p', name: 'shop', path: '/shop' }, autopilot: { position: 'free' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-12-25T09:05:00Z',
}
const layout = { template: '<div><slot name="title" /><slot /><slot name="dock" /></div>' }
async function show(forge?: Forge) {
    const page = mount(Release, { props: { ...frame, forge }, attachTo: document.body, global: { stubs: { AppLayout: layout } } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const section = (page: Page, head: string) => page.findAll('section, .rel-fold').find((s) => s.find('h2, summary').text().startsWith(head))!
/** What is said of the last release, folded away. */
const about = (page: Page) => page.find('.rel-details').text().replace(/\s+/g, ' ')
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
        expect(about(page)).toBe('The last release is 0.1.0, tagged v0.1.0 on 26 Dec. What is merged goes in by itself. Planned as release-notes-2026-12-30.')
        expect(section(page, 'Waits for').find('h2').text()).toBe('Waits for 1 of 2')
        expect(said(rows(page, 'Waits for')[0]!)).toEqual(['Connect a project', 'connect-a-project', 'In the queue', 'Second in the queue, P5'])
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since 0.1.0 2')
        expect(said(rows(page, 'Already in')[0]!)).toEqual(['Lead a project <b>by conversation</b>', 'project-conversations', 'Merged', 'Pull request #' + 141])
        expect(rows(page, 'Already in')[0]!.find('.n').text()).toBe('30 Dec')
        expect(said(rows(page, 'Already in')[1]!)).toEqual(['Pushed as it is', 'no task', 'Merged', ''])
        expect(section(page, 'Add a task').find('summary').text()).toBe('Add a task from the queue 2')
        expect(said(rows(page, 'Add a task')[0]!)).toEqual(['Conversations go on', 'conversations-live-on', 'Running', 'Autopilot, P5'])
        expect(said(rows(page, 'Add a task')[1]!)).toEqual(['Say what Reel cannot carry', 'what-reel-cannot-carry', 'In the queue', 'Waits for connect-a-project'])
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
        expect(rows(page, 'Add a task').map((r) => said(r).slice(2))).toEqual([['Under way', 'In Jig, P4'], ['Paused', 'Manual'], ['In the queue', '']])
        expect(page.text()).toContain('More than one release task is queued: also release-notes-2027-01-02.')
    })

    it('folds a long list until asked', async () => {
        answer.changes = Array.from({ length: 8 }, (_, i) => ({ ...answer.changes[1]!, commit: String(i), title: 'Change ' + i }))
        answer.queue = Array.from({ length: 4 }, (_, i) => queued('q' + i))
        const page = await show()
        expect(rows(page, 'Already in')).toHaveLength(5)
        expect(rows(page, 'Add a task')).toHaveLength(3)
        await button(page, 'Show 3 more').trigger('click')
        await button(page, 'Show 1 more').trigger('click')
        expect(rows(page, 'Already in')).toHaveLength(8)
        expect(rows(page, 'Add a task')).toHaveLength(4)
    })

    it('says that there is no release yet, and that the branch does not tell what a release described', async () => {
        answer = { ...answer, tag: null, released: '', described: false, plan: null }
        let page = await show()
        expect(page.find('.rel-head h2').text()).toBe('The first release')
        expect(about(page)).toBe('The project has no release yet: no tag names a number. The notes of a first release tell what the project does, not every pull request.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the first commit 2')
        expect(section(page, 'Waits for')).toBeUndefined()

        answer = { ...fixture(), tag: null, described: false, plan: null }
        page = await show()
        expect(page.find('.rel-head h2').text()).toBe('The next release')
        expect(about(page)).toBe('No tag names the number of the last release, which came with commit 1111111. What is merged goes in by itself. What was merged between its notes and the release is not known.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the last release 2')
    })

    it('answers no release among tags of several prefixes until the person says which', async () => {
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
        expect(about(page)).toContain('The last release is merged, as commit 1111111, and not tagged yet; the last tag is v0.1.0. What is merged goes in by itself.')
        expect(section(page, 'Already in').find('h2').text()).toBe('Already in, since the last release 2')
    })

    it('never takes a branch that was not read for one with nothing in it', async () => {
        answer = { ...answer, why: 'The forge was not reached.', commit: '', tag: null, released: '', changes: [] }
        let page = await show()
        expect(page.find('.banner').text()).toContain('The main branch was not read. The forge was not reached.')
        expect(page.find('.rel-head').exists()).toBe(false)
        expect(section(page, 'Already in')).toBeUndefined()
        expect(rows(page, 'Add a task')).toHaveLength(2)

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
    const inBar = (page: Page) => page.find('.rel-bar').text().replace(/\s+/g, ' ')
    const held = (why: string, more: Partial<Start> = {}): Start => ({ why, settings: false, found: false, choices: [], ...more })
    const go = (page: Page) => button(page, 'Go to the number')
    /** An answer of the start that comes when the test says so. */
    function late() {
        let come!: (got: Start) => void
        server.start.mockImplementationOnce(() => new Promise<Start>((resolve) => (come = resolve)))
        return (got: Start) => come(got)
    }
    /** The person comes back to the window some minutes later: the branch is read in full. */
    async function back(after: number) {
        vi.spyOn(Date, 'now').mockReturnValue(1_900_000_000_000 + after * 60_000)
        window.dispatchEvent(new Event('focus'))
        await flushPromises()
    }

    describe('before a release starts', () => {
        beforeEach(() => {
            answer.plan!.waits = []
        })
        afterEach(() => vi.restoreAllMocks())

        it('says what holds it in place of the step, with a way to check again', async () => {
            starting = held('The project asks for Node 24.', { settings: true })
            const page = await show()
            expect(inBar(page)).toContain('The release cannot start yet. The project asks for Node 24. Settings')
            expect(page.find('.rel-bar a').attributes('href')).toBe('/projects/p/settings')
            expect(go(page)).toBeUndefined()
            expect(acts(page).slice(0, 2)).toEqual(['Check again', 'Drop the plan'])
            expect(blue(page)).toEqual(['Check again'])
            starting = held('')
            await button(page, 'Check again').trigger('click')
            await flushPromises()
            expect(inBar(page)).not.toContain('cannot start')
            expect(go(page).attributes('disabled')).toBeUndefined()
        })

        it('holds the button until the first answer, and not when Reel does not answer', async () => {
            const first = late()
            const page = await show()
            expect(go(page).attributes('disabled')).toBeDefined()
            expect(inBar(page)).toContain('Checking what the start needs.')
            first(held(''))
            await flushPromises()
            expect(go(page).attributes('disabled')).toBeUndefined()
            expect(inBar(page)).not.toContain('Checking')

            server.start.mockRejectedValue(new Error('gone'))
            const silent = await show()
            expect(go(silent).attributes('disabled')).toBeUndefined()
            expect(inBar(silent)).not.toContain('Checking')
        })

        it('takes no answer to an earlier question, to close the step or to open it', async () => {
            const old = late()
            const page = await show()
            await back(1)
            expect(go(page).attributes('disabled')).toBeUndefined()
            old(held('No longer so.'))
            await flushPromises()
            expect(inBar(page)).not.toContain('No longer so.')

            const older = late()
            await back(2)
            starting = held('It holds now.')
            await back(3)
            older(held(''))
            await flushPromises()
            expect(inBar(page)).toContain('It holds now.')
            expect(go(page)).toBeUndefined()
        })

        it('looks at a first release again from the commit it is to count from', async () => {
            answer = { ...answer, released: '', tag: null }
            answer.plan!.waits = []
            server.start.mockImplementation(async (path: string) => held(path.includes('from=') ? '' : 'The title of ddddddd looks like a secret.'))
            const page = await show()
            expect(inBar(page)).toContain('The title of ddddddd looks like a secret.')
            expect(go(page)).toBeUndefined()
            await page.find('[aria-label="Count the first release from a commit"]').setValue(' abc ')
            await flushPromises()
            expect(server.start).toHaveBeenLastCalledWith(base + '/start?from=abc')
            await go(page).trigger('click')
            expect(posted()).toEqual([[base + '/prepare', { prefix: null, from: 'abc', answers: {} }]])

            // It is out while the page stands open: the next one counts from it.
            answer = { ...fixture(), plan: { ...fixture().plan!, waits: [] } }
            await back(1)
            expect(server.start).toHaveBeenLastCalledWith(base + '/start')
            expect(go(page)).toBeUndefined()
        })

        it('asks once the last wait is over, though only the tasks were read', async () => {
            answer = fixture()
            const page = await show()
            expect(server.start).not.toHaveBeenCalled()
            answer.plan!.waits = []
            await page.setProps({ now: '2026-12-25T09:06:00Z' })
            await flushPromises()
            expect(server.start).toHaveBeenCalledTimes(1)
            expect(go(page).attributes('disabled')).toBeUndefined()
        })

        it('offers what is unclear as ready answers, and sends the chosen', async () => {
            const choice: Choice = { id: 'number', text: 'Which file holds the number of the release?', recommended: 'VERSION', options: [{ value: 'VERSION', label: 'VERSION' }, { value: 'package.json', label: 'package.json' }] }
            starting = held('', { choices: [choice], found: true })
            const page = await show()
            expect(inBar(page)).toContain('Which file holds the number of the release?')
            expect(inBar(page)).toContain('you see it beside the number')
            const options = () => page.findAll('.rel-bar .option')
            expect(options().map((o) => [o.text(), o.attributes('aria-pressed')])).toEqual([['VERSION', 'true'], ['package.json', 'false']])
            expect(page.find('.rel-bar input').exists()).toBe(false)
            await go(page).trigger('click')
            expect(posted().at(-1)).toEqual([base + '/prepare', { prefix: null, from: '', answers: { number: 'VERSION' } }])
            await answered_('The level moved.')
            await options()[1]!.trigger('click')
            // A new answer keeps what was picked where it is still offered.
            await back(1)
            await go(page).trigger('click')
            expect(posted().at(-1)).toEqual([base + '/prepare', { prefix: null, from: '', answers: { number: 'package.json' } }])
        })

        it('says the server’s reason also where the branch was not read', async () => {
            answer = { ...answer, commit: '', why: 'Reel asks the forge nothing.', changes: [] }
            starting = held('At the level Commit Reel asks the forge nothing.', { settings: true })
            const page = await show()
            expect(inBar(page)).toContain('At the level Commit Reel asks the forge nothing. Settings')
            expect(inBar(page)).not.toContain('The main branch was not read, so nothing can be prepared.')
        })

        it('names a run of the release that failed, with its reason and a way to it', async () => {
            answer.failed = { id: 'run-0', reason: 'No attempt is left.' }
            const page = await show()
            const failure = page.findAll('.banner').find((b) => b.text().includes('No attempt is left.'))!
            expect(failure.text()).toContain('The last run of this release failed.')
            expect(failure.find('a').attributes('href')).toBe('/projects/p/runs/run-0')
        })
    })


    it('plans a release where the branch was not read', async () => {
        answer = { ...answer, commit: '', released: '', tag: null, why: 'At the level Commit Reel asks the forge nothing.', changes: [], plan: null, next: 'release-notes-2026-12-30' }
        const page = await show()
        expect(acts(page)).toContain('Plan the release')
    })

    it('plans a release with what is chosen on the page', async () => {
        answer.plan = null
        answer.next = 'release-notes-2026-12-30'
        const page = await show()
        expect(section(page, 'Waits for')).toBeUndefined()
        expect(bar(page)).toBe('2 changes are ready to go out. An agent reads them and proposes a number. To wait for more, add a task from the queue.')
        expect(acts(page)).toEqual(['Go to the number', 'Add', 'Add'])
        expect(blue(page)).toEqual(['Go to the number'])

        await button(page, 'Add').trigger('click')
        expect(rows(page, 'Waits for').map((r) => said(r)[1])).toEqual(['conversations-live-on'])
        expect(rows(page, 'Add a task')).toHaveLength(1)
        expect(bar(page)).toBe('1 task chosen. The release waits in the queue until it is merged, as release-notes-2026-12-30.')
        await button(page, 'Add').trigger('click')
        expect(bar(page)).toBe('2 tasks chosen. The release waits in the queue until they are merged, as release-notes-2026-12-30.')
        await button(page, 'Take out').trigger('click')
        expect(posted()).toEqual([])
        await button(page, 'Plan the release').trigger('click')
        expect(posted()).toEqual([[base + '/plan', { tasks: ['what-reel-cannot-carry'] }]])
        await answered_('A release is planned already, as x. Reload the page.')
        expect(page.find('.rel-bar [role="alert"]').text()).toBe('A release is planned already, as x. Reload the page.')
    })

    it('files the plan and prepares it by one press where nothing is waited for', async () => {
        answer.plan = null
        answer.next = 'release-notes-2026-12-30'
        const page = await show()
        await button(page, 'Go to the number').trigger('click')
        expect(posted()).toEqual([[base + '/plan', { tasks: [] }]])
        await answered_()
        expect(posted()[1]).toEqual([base + '/prepare', { prefix: null, from: '', answers: {} }])
        await answered_('The level moved.')
        expect(page.find('.rel-bar [role="alert"]').text()).toBe('The level moved.')

        // A plan that was refused prepares nothing.
        vi.mocked(router.post).mockReset()
        await button(page, 'Go to the number').trigger('click')
        await answered_('A release is planned already.')
        expect(posted()).toHaveLength(1)
    })

    it('adds to and takes out of a planned release, and says what it waits for', async () => {
        const page = await show()
        expect(bar(page)).toBe('One task is not merged yet. Wait for it, or take it out and go on.')
        expect(acts(page)).toEqual(['Go to the number', 'Drop the plan', 'Take out', 'Add', 'Add'])
        expect(button(page, 'Go to the number').attributes('disabled')).toBeDefined()
        await button(page, 'Take out').trigger('click')
        expect(posted().at(-1)).toEqual([base + '/wait', { task: 'connect-a-project', wait: false, revision: 7 }])
        const before = asked().length
        await answered_()
        expect(asked().length).toBe(before + 1)
        await button(page, 'Add').trigger('click')
        expect(posted().at(-1)).toEqual([base + '/wait', { task: 'conversations-live-on', wait: true, revision: 7 }])
        await answered_('Nothing was changed: the queue moved.')
        expect(rows(page, 'Add a task')[0]!.find('[role="alert"]').text()).toBe('Nothing was changed: the queue moved.')
        expect(page.findAll('[role="alert"]')).toHaveLength(1)

        answer.plan!.waits = [queued('x', { state: 'not_started' }), queued('y', { state: 'broken' })]
        await page.setProps({ now: '2026-12-25T09:06:00Z' })
        await flushPromises()
        expect(bar(page)).toBe('2 tasks are not merged yet. Wait for them, or take them out and go on.')
    })

    it('asks before it drops a plan, and only once everything is in says so', async () => {
        answer.plan!.waits = []
        const page = await show()
        expect(bar(page)).toBe('Everything is in. An agent reads the changes and proposes a number.')
        expect(blue(page)).toEqual(['Go to the number'])
        expect(button(page, 'Go to the number').attributes('disabled')).toBeUndefined()
        await button(page, 'Drop the plan').trigger('click')
        expect(posted()).toEqual([])
        expect(page.find('.rel-bar').text()).toContain('Drop release-notes-2026-12-30? It is given up in Jig and leaves the queue.')
        expect(acts(page).slice(0, 2)).toEqual(['Drop the plan', 'Keep it'])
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

    describe('while a release is under way', () => {
        const run = (more: Partial<ReleaseRun> = {}): ReleaseRun => ({ ...(JSON.parse(underWay) as Read).run!, node: 'n', stop: 3, ...more })
        const under = (more: Partial<ReleaseRun> = {}, read: Partial<Read> = {}) => {
            answer = { ...(JSON.parse(underWay) as Read), ...read, run: run(more) }
        }
        const change = (path: string): FileChange => ({ path, added: 1, removed: 0, lines: '@@ -1 +1 @@\n+x\n', unshown: '', leavable: false, unrelated: false })
        const preview: Pick<Preview, 'error' | 'changes' | 'digest' | 'to' | 'merges'> =
            { error: '', changes: [change('VERSION'), change('CHANGELOG.md')], digest: 'd1', to: 'merge', merges: true }
        beforeEach(() => {
            under()
            server.ask.mockImplementation(async (path: string) => structuredClone(path.endsWith('/preview') ? preview : answer))
        })
        const dock = (page: Page) => page.find('.rel-dock')
        const told = (c: string, more: Partial<ReleaseRun['told'][number]> = {}) => ({ commit: c.repeat(40), title: 'Told ' + c, task: '', request: 0, ...more })
        const run_ = '/projects/p/runs/run-1'

        it('prepares a release where nothing is waited for, and says why it cannot', async () => {
            answer = fixture()
            answer.plan!.waits = []
            const page = await show()
            await button(page, 'Go to the number').trigger('click')
            expect(posted()).toEqual([[base + '/prepare', { prefix: null, from: '', answers: {} }]])
            await answered_('Nothing was merged since the last release.')
            expect(page.find('.rel-bar [role="alert"]').text()).toBe('Nothing was merged since the last release.')

            answer = { ...answer, stale: true, why: 'The forge was not reached.' }
            await page.setProps({ now: '2026-12-25T09:06:00Z' })
            await flushPromises()
            expect(button(page, 'Go to the number').attributes('disabled')).toBeDefined()
            expect(page.find('.rel-bar').text()).toContain('The main branch was not read, so nothing can be prepared.')
        })

        it('asks the number on the page and answers the run', async () => {
            under({ need: 'question', stage: 'analyze', number: '', section: '', lines: [], questions: [{ id: 'release_number', text: 'Which?', options: ['0.2.0', '0.1.1'], steps: ['minor', 'patch'], recommended: '0.2.0', reason: 'A feature came.' }] })
            const page = await show()
            expect(dock(page).text()).toContain('Which number does this release get?')
            expect(dock(page).text()).toContain('Recommended: 0.2.0. A feature came.')
            expect(acts(page).filter((a) => !['0.2.0, minor', '0.1.1, patch'].includes(a))).toEqual(['Change', 'Write the notes for 0.2.0', 'Cancel the run'])
            expect(blue(page)).toEqual(['Write the notes for 0.2.0'])
            await page.find('[aria-label="Your own number"]').setValue('0.3.0')
            await button(page, 'Write the notes for 0.3.0').trigger('click')
            expect(posted()).toEqual([[run_ + '/answer', { node: 'n', stop: 3, answers: [{ id: 'release_number', choice: '0.3.0' }] }]])
            await answered_('The run has moved on.')
            expect(dock(page).find('[role="alert"]').text()).toBe('The run has moved on.')
        })

        it('says that why a run stopped is not in the record', async () => {
            under({ need: 'unknown', stage: 'implement', reason: '', number: '', section: '', lines: [] })
            const page = await show()
            expect(dock(page).text()).toContain('Why it stopped: no data')
            expect(dock(page).find('.nod').attributes('title')).toBe('The record does not say why.')
        })

        it('says why a run stopped, and leads to its page', async () => {
            under({ need: 'attempts', stage: 'analyze', reason: 'An input is of no known kind.', number: '', section: '', lines: [] })
            const page = await show()
            expect(dock(page).text()).toContain('The run stopped: no attempt is left at analyze.')
            expect(dock(page).text()).toContain('An input is of no known kind.')
            expect(acts(page)).toEqual(['Cancel the run'])
            const open = dock(page).find('a.btn.primary')
            expect([open.text(), open.attributes('href')]).toEqual(['Open the run', run_])

            under({ need: 'question', stage: 'analyze', reason: '', number: '', section: '', lines: [], questions: [{ id: 'notes', text: 'Which notes?', options: ['a'], steps: [''], recommended: 'a', reason: '' }] })
            const questioned = await show()
            expect(dock(questioned).text()).toContain('The run stopped: a question was asked at analyze.')
            expect(dock(questioned).text()).toContain('Which notes?')

            // The server capitalises a reason.
            under({ need: 'attempts', stage: 'analyze', reason: 'Going in circles: the same again.', number: '', section: '', lines: [] })
            const circling = dock(await show()).text()
            expect(circling).toContain('The run waits for you.')
            expect(circling).not.toContain('no attempt is left')

            for (const [need, says] of [['unknown', 'The run stopped: nobody knows how the last attempt of analyze ended.'], ['stopped', 'The run stopped: analyze was stopped.'], ['paused', 'The run is paused.']]) {
                under({ need, stage: 'analyze', reason: '', number: '', section: '', lines: [] })
                expect(dock(await show()).text()).toContain(says)
            }

            under({ need: 'class', stage: 'analyze', reason: '', number: '', section: '', lines: [] })
            expect(dock(await show()).text()).toContain('The run waits for you.')
        })

        it('shows the rules that were found beside the number, and there alone', async () => {
            const document = '# How this project releases'
            under({ need: 'question', stage: 'analyze', number: '', section: '', lines: [], document, raises: 'As in the earlier releases.', questions: [{ id: 'release_number', text: 'Which?', options: ['0.2.0'], steps: ['minor'], recommended: '0.2.0', reason: '' }] })
            const page = await show()
            expect(dock(page).text()).toContain('How this project releases')
            expect(dock(page).find('.rel-rules').text()).toContain('As in the earlier releases.')
            expect(dock(page).find('.rel-rules').text()).toContain('vX.Y.Z by a person')
            expect(page.find('.rel-document').exists()).toBe(false)

            under({ document })
            const written = await show()
            expect(written.find('.rel-document').exists()).toBe(true)
            expect(dock(written).find('.rel-rules').exists()).toBe(false)
        })

        describe('the rules that were found wrong', () => {
            const asksNumber = { need: 'question', stage: 'analyze', number: '', section: '', lines: [], questions: [{ id: 'release_number', text: 'Which?', options: ['0.2.0'], steps: ['minor'], recommended: '0.2.0', reason: '' }] }
            const document = '# How this project releases'
            const lines = (): Choice[] => [
                { id: 'number', text: 'Which file holds the number of the release?', options: [{ value: 'VERSION', label: 'VERSION' }, { value: '', label: 'Only in the tag' }], recommended: 'VERSION' },
                { id: 'tag', text: 'Who sets the tag of a release?', options: [{ value: 'by a person', label: 'A person' }, { value: 'by CI', label: 'CI, after the merge' }], recommended: 'by a person' },
            ]
            const pressed = (page: Page) => dock(page).findAll('.option').filter((o) => o.attributes('aria-pressed') === 'true').map((o) => o.text())
            beforeEach(() => void server.rules.mockImplementation(async () => ({ why: '', choices: lines() })))

            it('are corrected by a choice, and the run is begun again with them', async () => {
                under({ ...asksNumber, document })
                const page = await show()
                expect(server.rules).not.toHaveBeenCalled()
                await button(page, 'Change').trigger('click')
                await flushPromises()
                expect(server.rules.mock.calls).toEqual([['/projects/p/release/rules?run=run-1']])
                expect(pressed(page)).toEqual(['VERSION', 'A person'])
                // The number of notes that will not be written is not asked beside it.
                expect(button(page, 'Write the notes for 0.2.0')).toBeUndefined()
                expect(blue(page)).toEqual(['Start again with these rules'])
                expect(button(page, 'Start again with these rules').attributes('disabled')).toBeDefined()
                expect(dock(page).text()).toContain('The agent reads the changes again and asks for the number anew.')
                await button(page, 'CI, after the merge').trigger('click')
                await button(page, 'Start again with these rules').trigger('click')
                expect(posted()).toEqual([[base + '/correct', { run: 'run-1', node: 'n', stop: 3, answers: { number: 'VERSION', tag: 'by CI' } }]])
            })

            it('stay as they are when they are kept', async () => {
                under({ ...asksNumber, document })
                const page = await show()
                await button(page, 'Change').trigger('click')
                await flushPromises()
                await button(page, 'Only in the tag').trigger('click')
                await button(page, 'Leave the rules as they were').trigger('click')
                expect(blue(page)).toEqual(['Write the notes for 0.2.0'])
                await button(page, 'Change').trigger('click')
                await flushPromises()
                expect(pressed(page)).toEqual(['VERSION', 'A person'])
            })

            it('are offered anew after a refusal, and no more once the run has moved on', async () => {
                under({ ...asksNumber, document })
                const page = await show()
                await button(page, 'Change').trigger('click')
                await flushPromises()
                await button(page, 'Only in the tag').trigger('click')
                await button(page, 'Start again with these rules').trigger('click')
                const other = lines()
                other[0]!.options = [{ value: 'package.json', label: 'package.json' }]
                other[0]!.recommended = 'package.json'
                server.rules.mockImplementation(async () => ({ why: '', choices: other }))
                await answered_('The project changed since: choose again.')
                expect(dock(page).find('[role="alert"]').text()).toBe('The project changed since: choose again.')
                expect(pressed(page)).toEqual(['package.json', 'A person'])

                under({ ...asksNumber, document, id: 'run-2', stop: 1 })
                await page.setProps({ now: '2026-12-25T09:06:00Z' })
                await flushPromises()
                expect(button(page, 'Leave the rules as they were')).toBeUndefined()
                expect(blue(page)).toEqual(['Write the notes for 0.2.0'])
            })

            it('say why they cannot be changed', async () => {
                under({ ...asksNumber, document })
                server.rules.mockImplementation(async () => ({ why: 'The project has rules of its own by now.', choices: [] }))
                const page = await show()
                await button(page, 'Change').trigger('click')
                await flushPromises()
                expect(dock(page).find('[role="alert"]').text()).toBe('The project has rules of its own by now.')
                expect(button(page, 'Start again with these rules').attributes('disabled')).toBeDefined()
                server.rules.mockRejectedValue(new Error('gone'))
                await button(page, 'Leave the rules as they were').trigger('click')
                await button(page, 'Change').trigger('click')
                await flushPromises()
                expect(dock(page).find('[role="alert"]').text()).toBe('Reel does not answer, so the rules cannot be changed now. Reload the page.')
            })

            it('are changed here neither where the project wrote them nor where the number was given before', async () => {
                under({ ...asksNumber, document: '' })
                expect(button(await show(), 'Change')).toBeUndefined()
                under({ ...asksNumber, document, number: '0.2.0' })
                expect(button(await show(), 'Change')).toBeUndefined()
            })
        })

        it('shows the notes to read and sends them with the digest of what was shown', async () => {
            const page = await show()
            expect(page.find('.rel-head h2').text()).toBe('Release 0.2.0')
            expect(page.text()).toContain('Lead a project by conversation.')
            expect(page.text()).toContain('Nobody notices it.')
            expect(page.text()).toContain('Tag: vX.Y.Z by a person')
            expect(page.text()).toContain('What the pull request changes 2 files')
            expect(page.findAll('li.rel-line code').map((c) => c.text())).toEqual(['VERSION', 'CHANGELOG.md'])
            expect(dock(page).text()).toContain('Release 0.2.0 with these notes?')
            expect(acts(page)).toEqual(['Release 0.2.0', 'Cancel the run'])
            expect(blue(page)).toEqual(['Release 0.2.0'])
            expect(dock(page).find(`a[href="${run_}"]`).text()).toBe('Discuss the notes')
            expect(page.text()).toContain('Changed')
            expect(page.find('a[href="https://example.invalid/pull/140"]').exists()).toBe(true)
            await button(page, 'Release 0.2.0').trigger('click')
            expect(posted()).toEqual([[run_ + '/send', { node: 'n', stop: 3, digest: 'd1', merge: true }]])
            await answered_('Nothing was done. More was merged.')
            expect(dock(page).find('[role="alert"]').text()).toBe('Nothing was done. More was merged.')
            await button(page, 'Cancel the run').trigger('click')
            await button(page, 'Cancel the run').trigger('click')
            expect(posted().at(-1)).toEqual([run_ + '/cancel', { node: 'n', stop: 3 }])
        })

        it('offers no yes to what cannot be shown', async () => {
            server.ask.mockImplementation(async (path: string) => structuredClone(path.endsWith('/preview') ? { ...preview, error: 'The forge was not reached.', digest: '' } : answer))
            const page = await show()
            expect(button(page, 'Release 0.2.0').attributes('disabled')).toBeDefined()
            expect(dock(page).text()).toContain('The forge was not reached.')

            server.ask.mockImplementation(async (path: string) => structuredClone(path.endsWith('/preview') ? preview : { ...answer, stale: true, why: 'No network.' }))
            const stale = await show()
            expect(button(stale, 'Release 0.2.0').attributes('disabled')).toBeDefined()
            expect(dock(stale).text()).toContain('The main branch was not read, so nothing is sent.')
        })

        it('adds what was merged after the notes, and offers no yes', async () => {
            under({ base: 'e'.repeat(40), told: [told('4')] })
            const page = await show()
            expect(section(page, 'Merged after the notes').findAll('.rel-row')).toHaveLength(1)
            expect(dock(page).text()).toContain('1 pull request was merged after these notes. Add it?')
            expect(acts(page)).toEqual(['Add them to the notes', 'Cancel the run'])
            expect(blue(page)).toEqual(['Add them to the notes'])
            await button(page, 'Add them to the notes').trigger('click')
            expect(posted()).toEqual([[base + '/add', { run: 'run-1' }]])
            await answered_('The level moved.')
            expect(dock(page).find('[role="alert"]').text()).toBe('The level moved.')
        })

        it('reads the branch anew when the run has moved, not only the records', async () => {
            const fresh = JSON.parse(underWay) as Read
            // A live message reads the records over the branch as it was: behind the run's base.
            let now: Read = { ...fresh, run: run({ status: 'running', need: '', stage: 'implement', again: false, base: 'e'.repeat(40) }) }
            server.ask.mockImplementation(async (path: string) => {
                if (path.endsWith('/preview')) return structuredClone(preview)
                return structuredClone(path.includes('live=1') ? now : { ...now, commit: now.run!.base })
            })
            const page = await show()
            now = { ...fresh, run: run({ base: 'e'.repeat(40) }) }
            await page.setProps({ now: '2026-12-25T09:06:00Z' })
            await flushPromises()
            expect(asked().filter((p) => p.endsWith('/release/read'))).toHaveLength(2)
            expect(blue(page)).toEqual(['Release 0.2.0'])
        })

        it('counts as merged after the notes only what is newer than what they were told', async () => {
            const older = (JSON.parse(underWay) as Read).changes
            under({ base: 'e'.repeat(40), told: [told('3')] }, { changes: [{ ...older[1]!, commit: '9'.repeat(40), title: 'Newer' }, older[0]!, older[1]!] })
            const page = await show()
            expect(section(page, 'Merged after the notes').findAll('.rel-row').map((r) => r.find('.what b').text())).toEqual(['Newer'])
        })

        it('draws the notes from their marks, as text alone', async () => {
            under({ section: '## 0.2.0\n\n- **Lead a project** by `talk`, <i>as it is</i>,\n  on two lines.\n- Two\nAfter.' })
            const page = await show()
            const listed = page.find('.rel-notes')
            expect(listed.find('h3').text()).toBe('0.2.0')
            expect(listed.find('b').text()).toBe('Lead a project')
            expect(listed.find('code').text()).toBe('talk')
            expect(listed.find('i').exists()).toBe(false)
            expect(listed.findAll('li').map((l) => l.text())).toEqual(['0.2.0', 'Lead a project by talk, <i>as it is</i>, on two lines.', 'Two', 'After.'])
        })

        it('names a change that is left out by what the run was told, also once it is released', async () => {
            under({ told: [told('3'), told('4', { title: 'Quiet one', task: 'quiet', request: 7 })] }, { changes: [] })
            const page = await show()
            const row = rows(page, 'Left out of the notes')[0]!
            expect(row.find('.what b').text()).toBe('Quiet one')
            expect(row.find('.what code').text()).toBe('quiet')
            expect(row.find('.why.wide').text()).toBe('Nobody notices it.')
            expect(row.text()).toContain('Pull request #7')
        })

        it('says of a run what is so of it', async () => {
            const changes = Array.from({ length: 7 }, (_, i) => told(String(i)))
            under({ need: 'question', stage: 'analyze', number: '', section: '', lines: [], told: changes, questions: [{ id: 'release_number', text: 'Which?', options: ['0.2.0', '0.1.1', 'soon'], steps: ['minor', 'patch', ''], recommended: '0.2.0', reason: 'A feature came.' }] })
            let page = await show()
            expect(about(page)).not.toContain('goes in by itself')
            expect(about(page)).toContain('Everything you chose is in. An agent has read all 7 changes.')
            expect(page.findAll('.option').map((o) => o.text())).toEqual(['0.2.0, minor', '0.1.1, patch', 'soon'])
            expect(rows(page, 'In this release')).toHaveLength(5)
            expect(rows(page, 'In this release')[0]!.find('.what b').text()).toBe('Told 0')
            await button(page, 'Show 2 more').trigger('click')
            expect(rows(page, 'In this release')).toHaveLength(7)

            under()
            page = await show()
            const head = about(page)
            expect(head).not.toContain('goes in by itself')
            expect(head).toContain('The notes tell everything merged up to abababa, the newest commit of the main branch. A second agent held each line against the changes.')
            expect(page.find('.rel-now').text()).toContain(', so that the notes stay true while you read.')
        })

        it('writes, sends and waits with no amber and no blue button', async () => {
            under({ status: 'running', need: '', stage: 'implement', again: false })
            let page = await show()
            expect(page.find('.rel-bar').text()).toContain('Agents are writing the notes.')
            expect(acts(page)).toEqual(['Cancel the run'])
            expect(page.find('.rel-dock').exists()).toBe(false)
            expect(page.text()).toContain('Reel holds back its own merges here until')

            under({ status: 'completed', need: '', request: 'https://example.invalid/pull/150', open: true, again: false })
            page = await show()
            expect(page.find(`a[href="https://example.invalid/pull/150"]`).exists()).toBe(true)
            expect(page.find('.rel-bar').text()).toContain('It is merged once its checks pass.')
            expect(acts(page)).toEqual([])
        })

        it('gives a way on from a release that ended unmerged, and says how it ended', async () => {
            const ended = { status: 'completed', need: '', again: true, open: false }
            under({ ...ended, request: 'https://example.invalid/pull/150', left: 'a check failed' })
            let page = await show()
            const bar_ = () => page.find('.rel-bar').text().replace(/\s+/g, ' ')
            expect(bar_()).toContain('The pull request was not merged: a check failed.')
            expect(page.find(`a[href="https://example.invalid/pull/150"]`).exists()).toBe(true)
            expect(acts(page)).toEqual(['Prepare it anew', 'Drop the plan'])
            expect(blue(page)).toEqual(['Prepare it anew'])
            expect(page.find('.rel-dock').exists()).toBe(false)
            await button(page, 'Prepare it anew').trigger('click')
            expect(posted()).toEqual([[base + '/prepare', { prefix: null, from: '', answers: {} }]])
            await answered_('The level moved.')
            expect(page.find('.rel-bar [role="alert"]').text()).toBe('The level moved.')
            await button(page, 'Drop the plan').trigger('click')
            await button(page, 'Drop the plan').trigger('click')
            expect(posted().at(-1)).toEqual([base + '/drop', { task: 'release-notes-2026-12-30', revision: 7 }])

            under({ ...ended, request: 'https://example.invalid/pull/150', left: '' })
            page = await show()
            expect(bar_()).toContain('is open, and its merge is yours.')

            under({ ...ended, request: '', left: '', branch: 'task/release-notes' })
            page = await show()
            expect(bar_()).toContain('The notes were sent as the branch task/release-notes; no request was opened.')
        })

        it('offers to add what was merged beside preparing anew and dropping the plan', async () => {
            under({ status: 'completed', need: '', again: true, open: false, left: 'a check failed', request: 'https://example.invalid/pull/150', base: 'e'.repeat(40) })
            const page = await show()
            expect(acts(page)).toEqual(['Add them to the notes', 'Prepare it anew', 'Drop the plan'])
            expect(blue(page)).toEqual(['Add them to the notes'])
            expect(about(page)).toContain('The main branch is at')
            await button(page, 'Add them to the notes').trigger('click')
            expect(posted().at(-1)![0]).toBe(base + '/add')
            await answered_('The last release is no longer that one.')
            expect(page.find('.rel-bar [role="alert"]').text()).toBe('The last release is no longer that one.')
        })

        it('says that it is not known whether a release was merged, and offers no other', async () => {
            const url = 'https://example.invalid/pull/150'
            under({ status: 'completed', need: '', again: false, open: false, unknown: true, left: 'it may have been merged: GitHub could not be asked', request: url })
            const page = await show()
            expect(page.find('.rel-bar').text()).toContain('Reel does not know whether it was merged')
            expect(page.find('.rel-bar').text()).not.toContain('was not merged')
            expect(page.find(`.rel-bar a[href="${url}"]`).exists()).toBe(true)
            expect(acts(page)).toEqual(['Drop the plan'])
            expect(blue(page)).toEqual([])
            await button(page, 'Drop the plan').trigger('click')
            expect(page.find('.rel-bar').text()).toContain('does not know whether it was merged')
        })

        it('names no commit for a last release that nothing shows', async () => {
            under({ status: 'completed', need: '', merged: true, again: false, tag: 'v1.1.0', tagRule: 'vX.Y.Z by a person' }, { untagged: true, released: '', recorded: true, tag: null, held: null })
            const page = await show()
            const head = about(page)
            expect(head).toContain('The last release is merged and not tagged yet.')
            expect(head).toContain('Which commit brought it cannot be told')
            expect(head).not.toContain('The project has no release yet')
            expect(page.find('.rel-bar').text()).toContain('Tag the commit that merged it as v1.1.0')
        })

        it('takes a release that a tag tells of for the last, where no commit is known for it', async () => {
            const last = { name: 'v1.2.0', number: '1.2.0', at: '2026-12-01T10:00:00Z' }
            under({ status: 'completed', need: '', merged: true, again: false }, { untagged: false, released: '', recorded: false, tag: last, held: null })
            const page = await show()
            const head = about(page)
            expect(head).toContain('The last release is 1.2.0, tagged v1.2.0')
            expect(head).toContain('Which commit brought it cannot be told')
            expect(head).not.toContain('The project has no release yet')
        })

        it('shows which of the four steps it is at, and what came of those behind', async () => {
            const at = async (more: Partial<ReleaseRun>, read: Partial<Read> = {}) => {
                under(more, read)
                const page = await show()
                return page.findAll('.rel-steps li').map((l) => (l.attributes('aria-current') ? '> ' : '') + l.text())
            }
            const ask = { need: 'question', stage: 'analyze', number: '', section: '', lines: [] }
            expect((await at(ask))[1]).toBe('> 2. Numberyou choose')
            expect((await at({ ...ask, status: 'running', need: '' }))[1]).toBe('> 2. Numberan agent proposes')
            expect((await at({ status: 'running', need: '', stage: 'implement' }))[2]).toBe('> 3. Notesan agent writes')
            expect(await at({})).toEqual(['1. What goes in2 changes', '2. Number0.2.0', '> 3. Notesyou read them', '4. Releaseafter your yes'])
            expect((await at({ status: 'completed', need: '', open: true, again: false }))[3]).toBe('> 4. Releaseafter your yes')
            expect((await at({ status: 'completed', need: '', merged: true, again: false }, { untagged: true }))[3]).toBe('> 4. Releasemerged')
            // One that is out makes room for the next.
            expect((await at({ status: 'completed', need: '', merged: true, again: false }, { untagged: false }))[0]).toBe('> 1. What goes inyou choose')
        })

        it('says why a run stopped', async () => {
            under({ status: 'waiting', need: 'attempts', stage: 'implement', again: false })
            const page = await show()
            expect(dock(page).find(`a[href="${run_}"]`).exists()).toBe(true)
            expect(acts(page)).toEqual(['Cancel the run'])
        })

        it('asks for no tag where the rules name none, and names no last tag that is not there', async () => {
            under({ status: 'completed', need: '', merged: true, again: false, tagRule: '', tag: '' }, { untagged: true, released: 'f'.repeat(40), tag: null, held: null })
            const page = await show()
            expect(page.text()).not.toContain('It is out once it is tagged')
            expect(about(page)).toContain('and not tagged yet.')
            expect(about(page)).not.toContain('the last tag is')
        })

        it('asks for the tag of a release that is merged, with the text to copy', async () => {
            under({ status: 'completed', need: '', merged: true, again: false, request: 'https://example.invalid/pull/150' }, { untagged: true, released: 'f'.repeat(40), held: null })
            const page = await show()
            expect(page.find('.rel-bar').text()).toContain('0.2.0 is merged. It is out once it is tagged.')
            expect(page.find('.rel-bar').text()).toContain('v0.2.0')
            expect(page.find('.rel-bar').text()).toContain('vX.Y.Z by a person')
            expect(page.find<HTMLTextAreaElement>('.rel-bar textarea').element.value).toBe('- Lead a project by conversation.')
            expect(acts(page)).toEqual([])
            expect(page.findAll('.rel-way li').map((l) => l.text())).toEqual(['Sent', 'Checks passed', 'Merged', 'Tagged'])
            expect(page.text()).not.toContain('Waiting for you')
        })
    })

    it('stands in the rail after the queue and the reviews', () => {
        const rail = mount(Rail, { props: { href: '/projects/p', section: 'release' }, global: { stubs: { Link: { template: '<a><slot /></a>' } } } })
        const names = rail.findAll('a').map((a) => a.attributes('aria-label'))
        const queue = names.indexOf('Queue')
        expect(names.slice(queue, queue + 5)).toEqual(['Queue', 'Flow', 'Reviews', 'Release', 'Specs'])
        expect(rail.find('[aria-current="page"]').attributes('aria-label')).toBe('Release')
    })
})

function asked() {
    return server.ask.mock.calls.map((c) => c[0] as string)
}
