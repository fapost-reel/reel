import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import SideList from './components/SideList.vue'
import NewTask from './pages/NewTask.vue'
import Project from './pages/Project.vue'
import type { Frame, Queued, RunEntry, Routes } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    sessionStorage.clear()
    vi.mocked(router.post).mockReset()
})
afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
})

const executor = { runtime: 'claude-code', provider: 'anthropic', model: 'sonnet' }
const routes: Routes = {
    error: '',
    classes: [
        { class: 'T1', stages: [{ name: 'analyze', writes: 'report', executor }, { name: 'verify', writes: 'check_results', executor: { runtime: 'reel', provider: '', model: '' } }] },
        { class: 'T2', stages: [] },
    ],
}
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'pull_request' },
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const manual = (status: string, mode = 'manual') => ({ id: 'r', task: 'other-work', mode, status, strip: [] }) as unknown as RunEntry

const show = (props: Partial<Frame> & { routes?: Routes; queued?: Queued | null; startable?: string } = {}) =>
    mount(NewTask, { props: { ...frame, routes, queued: null, startable: '', ...props }, attachTo: document.body })
type Page = ReturnType<typeof show>

const input = (page: VueWrapper, name: string) => page.find<HTMLInputElement>('[name="' + name + '"]')
const lines = (page: VueWrapper) => page.findAll<HTMLInputElement>('[name="criterion"]')
const button = (page: VueWrapper, text: string) => page.findAll('button').find((b) => b.text() === text)!
const start = (page: VueWrapper) => button(page, 'Create and start')
const queue = (page: VueWrapper) => button(page, 'Add to queue')
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
async function answer(errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}
async function fill(page: Page) {
    await input(page, 'title').setValue('Fix the login')
    await input(page, 'goal').setValue('People cannot sign in.')
    await lines(page)[0].setValue('A person signs in')
}
const filled = (page: Page) => [input(page, 'title').element.value, input(page, 'goal').element.value, ...lines(page).map((l) => l.element.value)]
const typed = ['Fix the login', 'People cannot sign in.', 'A person signs in']
const blank = ['', '', '']

describe('the draft', () => {
    it('stays through a live refresh and a remount', async () => {
        const page = show()
        await fill(page)
        await page.setProps({ runs: [manual('running')], now: '2026-01-01T12:00:09Z' })
        expect(filled(page)).toEqual(typed)
        page.unmount()
        expect(filled(show())).toEqual(typed)
    })

    it('is kept apart for each project', async () => {
        await fill(show())
        expect(filled(show({ project: { id: 'q', name: 'other', path: '/other' } }))).toEqual(blank)
    })

    it('is cleared once the task is created, also when the page has already gone', async () => {
        const first = show()
        await fill(first)
        await start(first).trigger('click')
        first.unmount()
        await answer()
        expect(sessionStorage.length).toBe(0)

        const page = show()
        await fill(page)
        await queue(page).trigger('click')
        await answer()
        expect(filled(page)).toEqual(blank)
        expect(sessionStorage.length).toBe(0)
    })

    it('is cleared when the task was saved but not started, and the alert stays', async () => {
        const page = show()
        await fill(page)
        await start(page).trigger('click')
        await answer({ saved: 'The task is saved, but the run could not start. Start it with Run a task.' })
        await page.setProps({ now: '2026-01-01T12:00:09Z' })
        expect(filled(page)).toEqual(blank)
        expect(sessionStorage.length).toBe(0)
        expect(page.find('[role="alert"]').text()).toContain('The task is saved, but')
    })

    it('stays after a refusal, with the alert above the actions', async () => {
        const page = show()
        await fill(page)
        await start(page).trigger('click')
        await answer({ start: 'The checkout is not clean.' })
        await page.setProps({ runs: [], now: '2026-01-01T12:00:09Z' })
        expect(page.find('[role="alert"]').text()).toBe('The checkout is not clean.')
        expect(filled(page)).toEqual(typed)
    })

    it('survives storage that is broken or missing', async () => {
        sessionStorage.setItem('reel.new-task.p', '{not json')
        expect(filled(show())).toEqual(blank)
        sessionStorage.setItem('reel.new-task.p', JSON.stringify({ title: 'Kept', priority: 0, class: 'T9', criteria: 'no' }))
        const page = show()
        expect(input(page, 'title').element.value).toBe('Kept')
        expect(lines(page)).toHaveLength(1)
        expect(page.find('[data-field="class"] [aria-pressed="true"]').text()).toBe('T1')
        expect(page.find('[data-field="priority"] [aria-pressed="true"]').text()).toBe('0')
        vi.stubGlobal('sessionStorage', { getItem: () => { throw new Error('no') }, setItem: () => { throw new Error('no') }, removeItem: () => { throw new Error('no') } })
        const without = show()
        await fill(without)
        await queue(without).trigger('click')
        await answer()
        expect(filled(without)).toEqual(blank)
    })
})

describe('field errors', () => {
    const errors = { id: 'This id is taken. Choose another.', goal: 'Say what and why.', criteria: 'Write one criterion.', priority: 'Choose a priority.' }

    it('stand under their fields, tied to them, with the first one focused', async () => {
        const page = show()
        await fill(page)
        await queue(page).trigger('click')
        await answer(errors)
        await page.setProps({ now: '2026-01-01T12:00:09Z' })
        for (const [name, text] of [['id', errors.id], ['goal', errors.goal]]) {
            const field = input(page, name)
            expect(field.attributes('aria-invalid')).toBe('true')
            const said = field.attributes('aria-describedby')!.split(' ').map((id) => document.getElementById(id)?.textContent?.trim())
            expect(said).toContain(text)
        }
        expect(input(page, 'title').attributes('aria-invalid')).toBeUndefined()
        expect(lines(page)[0].attributes('aria-invalid')).toBe('true')
        expect(page.text()).toContain(errors.criteria)
        expect(page.text()).toContain(errors.priority)
        expect(page.find('[role="alert"]').text()).toBe('Nothing was created. Correct the marked fields.')
        expect(document.activeElement).toBe(input(page, 'id').element)
        expect(filled(page)).toEqual(typed)
    })

    it('focuses the chosen button when a row of buttons is the first', async () => {
        const page = show()
        await queue(page).trigger('click')
        await answer({ class: 'Choose a class.' })
        expect(document.activeElement).toBe(page.find('[data-field="class"] [aria-pressed="true"]').element)
    })

    it('go away one by one as their fields are edited', async () => {
        const page = show()
        await queue(page).trigger('click')
        await answer({ ...errors, title: 'Give the task a title.' })
        await input(page, 'goal').setValue('Because.')
        expect(input(page, 'goal').attributes('aria-invalid')).toBeUndefined()
        expect(input(page, 'title').attributes('aria-invalid')).toBe('true')
        // The id follows the title, so what was said about it is about another id now.
        await input(page, 'title').setValue('New')
        expect(input(page, 'title').attributes('aria-invalid')).toBeUndefined()
        expect(input(page, 'id').attributes('aria-invalid')).toBeUndefined()
        await lines(page)[0].setValue('x')
        expect(page.text()).not.toContain(errors.criteria)
        await page.find('[data-field="priority"] button').trigger('click')
        expect(page.text()).not.toContain(errors.priority)
    })
})

describe('sending', () => {
    it('sends what the form says, priority 0 included and blank criteria left out', async () => {
        const page = show()
        await fill(page)
        await button(page, 'Add a criterion').trigger('click')
        await button(page, 'Add a criterion').trigger('click')
        await lines(page)[2].setValue('The error says why')
        await button(page, 'T2').trigger('click')
        await page.find('[data-field="priority"] button').trigger('click')
        await queue(page).trigger('click')
        expect(sent()).toEqual([
            ['/projects/p/tasks', {
                id: 'fix-the-login', title: 'Fix the login', goal: 'People cannot sign in.',
                criteria: ['A person signs in', 'The error says why'], class: 'T2', depth: '', priority: 0, start: false,
            }],
        ])
    })

    it('starts from T1 and priority 4, and says what a priority means', async () => {
        const page = show()
        expect(page.find('[data-field="class"] [aria-pressed="true"]').text()).toBe('T1')
        expect(page.find('[data-field="priority"] [aria-pressed="true"]').text()).toBe('4')
        expect(page.text()).toContain('4: an improvement or a new capability')
        expect(page.text()).toContain('A stage may ask to raise it, or to lower it with a reason.')
        await page.find('[data-field="priority"] button').trigger('click')
        expect(page.text()).toContain('0: broken or dangerous')
    })

    it('happens once however often a button is pressed, and says what it waits for', async () => {
        const page = show()
        await fill(page)
        await start(page).trigger('click')
        await start(page).trigger('click')
        await queue(page).trigger('click')
        expect(sent()).toHaveLength(1)
        expect(sent()[0][1]).toMatchObject({ start: true })
        expect(start(page).attributes('disabled')).toBeDefined()
        expect(queue(page).attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('Starting. Reel asks git and GitHub first, which takes a few seconds.')
    })

    it('never happens on Enter, which spends tokens', async () => {
        const page = show()
        await fill(page)
        for (const field of page.findAll('input')) await field.trigger('keydown', { key: 'Enter' })
        // No form to submit and no button that would submit one.
        expect(page.find('form').exists()).toBe(false)
        expect(page.findAll('button').filter((b) => b.attributes('type') !== 'button')).toEqual([])
        expect(sent()).toEqual([])
    })

    it('has one main button and a way back', () => {
        const page = show()
        expect(page.findAll('.btn.primary').map((b) => b.text())).toEqual(['Create and start'])
        expect(page.findAll('a').find((a) => a.text() === 'Cancel')!.attributes('href')).toBe('/projects/p')
    })

    it('asks for the account, keeps it and sends the same creation again', async () => {
        vi.useFakeTimers()
        const page = show()
        await fill(page)
        await start(page).trigger('click')
        await answer({ start: 'Choose the GitHub account.', accounts: 'ada,bob' })
        await page.findAll('.accounts button')[1].trigger('click')
        await answer()
        await vi.runAllTimersAsync()
        expect(sent()[1]).toEqual(['/projects/p/account', { login: 'bob' }])
        expect(sent()[2]).toEqual(sent()[0])
        expect(sessionStorage.length).toBe(1)
        expect(filled(page)).toEqual(typed)
    })
})

describe('a refused choice of account', () => {
    it('does not turn a start into a filing when the next choice goes through', async () => {
        vi.useFakeTimers()
        const page = show()
        await fill(page)
        await start(page).trigger('click')
        await answer({ start: 'Choose the GitHub account.', accounts: 'ada,bob' })
        await page.findAll('.accounts button')[1].trigger('click')
        await answer({ action: 'That account may not push here.' })
        await page.findAll('.accounts button')[0].trigger('click')
        expect(page.text()).not.toContain('Starting.')
        await answer()
        await vi.runAllTimersAsync()
        expect(sent().at(-1)).toEqual(sent()[0])
        expect(sent().at(-1)![1]).toMatchObject({ start: true })
    })
})

describe('criteria', () => {
    it('gets a line after Enter and focuses it, but not while a word is composed', async () => {
        const page = show()
        await lines(page)[0].setValue('one')
        await lines(page)[0].trigger('keydown', { key: 'Enter', isComposing: true })
        expect(lines(page)).toHaveLength(1)
        await lines(page)[0].trigger('keydown', { key: 'Enter' })
        await flushPromises()
        expect(lines(page)).toHaveLength(2)
        expect(document.activeElement).toBe(lines(page)[1].element)
    })

    it('removes the line asked for and always keeps one', async () => {
        const page = show()
        await lines(page)[0].setValue('one')
        await button(page, 'Add a criterion').trigger('click')
        await lines(page)[1].setValue('two')
        await page.find('[aria-label="Remove criterion 1"]').trigger('click')
        expect(lines(page).map((l) => l.element.value)).toEqual(['two'])
        await page.find('[aria-label="Remove criterion 1"]').trigger('click')
        expect(lines(page).map((l) => l.element.value)).toEqual([''])
        expect(page.find('[aria-label="Remove criterion 1"]').attributes('disabled')).toBeDefined()
    })

    it('has a label for every field', () => {
        const page = show()
        for (const field of page.findAll('input, textarea')) expect(page.find('label[for="' + field.attributes('id') + '"]').exists()).toBe(true)
    })
})

describe('the id', () => {
    it('follows the title until it is edited, and again once it is emptied', async () => {
        const page = show()
        const id = () => input(page, 'id').element.value
        await input(page, 'title').setValue('Fix the login')
        expect(id()).toBe('fix-the-login')
        await input(page, 'id').setValue('login')
        await input(page, 'title').setValue('Fix the sign in')
        expect(id()).toBe('login')
        await input(page, 'id').setValue('')
        // Not refilled under the person's hands.
        expect(id()).toBe('')
        await input(page, 'id').trigger('blur')
        expect(id()).toBe('fix-the-sign-in')
        await input(page, 'title').setValue('Other')
        expect(id()).toBe('other')
    })
})

describe('the route of the class', () => {
    it('lists the stages, what they write and what runs them', () => {
        const text = show().find('aside').text()
        expect(text).toContain('Route T1')
        expect(text).toContain('analyze')
        expect(text).toContain('writes report')
        expect(text).toContain('claude-code / anthropic / sonnet')
        expect(text).toContain('writes check results')
        expect(text).toContain('Reel itself')
        expect(text).toContain('The brief cannot be changed once it is saved. A change is a new version.')
    })

    it('says when a class has none, and then nothing can be started', async () => {
        const page = show()
        await button(page, 'T2').trigger('click')
        expect(page.find('aside').text()).toContain('No route for T2 in this project yet. The task can wait in the queue, but Reel cannot run it.')
        expect(page.find('.new-bar').text()).toContain('There is no route for T2, so this task can only go to the queue.')
        expect(start(page).attributes('disabled')).toBeDefined()
        expect(queue(page).attributes('disabled')).toBeUndefined()
    })

    it('shows why the routes cannot be read, rather than that there is none', () => {
        const page = show({ routes: { error: 'The process file cannot be read.', classes: [] } })
        expect(page.find('aside').text()).toContain('The process file cannot be read.')
        expect(page.text()).not.toContain('No route for')
        expect(start(page).attributes('disabled')).toBeDefined()
    })
})

describe('what stands in the way of a start', () => {
    it('is said, with the start unavailable', () => {
        const page = show({ startable: 'This Reel has no machine to run on.', runs: [manual('running')] })
        expect(page.text()).toContain('This Reel has no machine to run on.')
        expect(page.text()).not.toContain('works in the checkout')
        expect(start(page).attributes('disabled')).toBeDefined()
        expect(queue(page).attributes('disabled')).toBeUndefined()
    })

    it('is a manual run that is not finished', async () => {
        const said = 'The run of other-work works in the checkout, so Create and start puts this task in the queue.'
        const page = show()
        for (const status of ['running', 'waiting', 'ready']) {
            await page.setProps({ runs: [manual(status)] })
            expect(page.text()).toContain(said)
        }
        for (const status of ['completed', 'failed', 'cancelled', 'superseded']) {
            await page.setProps({ runs: [manual(status)] })
            expect(page.text()).not.toContain('works in the checkout')
        }
        await page.setProps({ runs: [manual('running', 'free')] })
        expect(page.text()).not.toContain('works in the checkout')
    })
})

describe('after a task went to the queue', () => {
    const queued = (more: Partial<Queued> = {}): Queued => ({ id: 'fix-login', class: 'T1', why: '', taken: false, ...more })
    const said = (more: Partial<Queued> = {}, props: Parameters<typeof show>[0] = {}) =>
        show({ queued: queued(more), ...props }).find('.queued').text()
    const autopilot = (position: 'off' | 'stops' | 'free', suspended = '', reach: Frame['autopilot']['reach'] = 'pull_request') => ({ autopilot: { position, suspended, reach } })

    it('says where it is and who takes it', () => {
        const page = show({ queued: queued() })
        expect(page.find('.queued').attributes('role')).toBe('status')
        expect(page.find('.queued').text()).toBe('fix-login is in the queue. The autopilot takes it when its turn comes and goes as far as Pull request, without asking you.')
        expect(filled(page)).toEqual(blank)
    })

    it('says that a manual run holds the checkout', () => {
        expect(said({ taken: true })).toContain('A manual run works in the checkout, so fix-login went to the queue instead of starting.')
    })

    it('gives the one reason it will not be taken, or how it will', () => {
        expect(said({ why: 'it stands on an epic' }, autopilot('off'))).toContain('The autopilot leaves it: it stands on an epic.')
        expect(said({ why: 'it is paused.' }, autopilot('off'))).not.toContain('..')
        expect(said({ why: 'it stands on an epic' }, autopilot('off'))).not.toContain('is off')
        expect(said({ class: 'T2' }, autopilot('off'))).toContain('There is no route for T2 in this project yet')
        expect(said({}, autopilot('off', 'Three runs failed.'))).toContain('The autopilot is off, so nothing starts it by itself. Switch it on, or start it with Run a task.')
        expect(said({}, autopilot('free', 'Three runs failed.'))).toContain('The autopilot is suspended')
        expect(said({}, autopilot('stops', '', 'ask'))).toContain('every run shows what it would send and waits')
        expect(said({ class: 'T2' }, { routes: { error: 'Broken.', classes: [] } })).not.toContain('no route')
    })

    it('is not shown while a refusal is', async () => {
        const page = show({ queued: queued() })
        await queue(page).trigger('click')
        await answer({ title: 'Give the task a title.' })
        expect(page.find('.queued').exists()).toBe(false)
    })
})

describe('the way to the page', () => {
    const link = (page: VueWrapper) => page.findAll('a').find((a) => a.text() === 'New task')

    it('stands beside Run a task', () => {
        const page = mount(SideList, { props: { frame } })
        expect(link(page)!.attributes('href')).toBe('/projects/p/tasks/new')
    })

    it('is offered on a project with no runs', () => {
        const page = mount(Project, {
            props: { ...frame, run: null, node: null, waiting: null, journal: { run: '', events: [], cursor: 0, before: 0, older: false, replaced: false } },
        })
        expect(page.find('.empty a').attributes('href')).toBe('/projects/p/tasks/new')
        expect(page.find('.empty a').text()).toBe('New task')
    })
})

describe('the route of a new task', () => {
    const list = (...names: string[]) => names.map((name) => ({ name, writes: '', executor }))
    const depths: Routes = {
        error: '',
        depth: 'lean',
        classes: ['T1', 'T2', 'T3'].map((name) => ({
            class: name, stages: list('analyze', 'plan', 'verify'), lean: list('analyze', 'verify'), hotfix: list('implement'),
        })),
    }
    const depth = (page: VueWrapper, name: string) => page.find('[data-field="depth"]').findAll('button').find((b) => b.text() === name)!
    const stages = (page: VueWrapper) => page.findAll('.task-route li b').map((b) => b.text())
    const priorities = (page: VueWrapper) => page.find('[data-field="priority"]').findAll('button')
    const last = () => sent().at(-1)![1] as { depth: string; priority: number }

    it('follows the class and the depth, and says what My setting is', async () => {
        const page = show({ routes: depths })
        await fill(page)
        expect(page.find('[data-field="depth"]').findAll('button').map((b) => [b.text(), b.attributes('aria-pressed')])).toEqual([
            ['My setting', 'true'], ['Full', 'false'], ['Lean', 'false'], ['Hotfix', 'false'],
        ])
        expect(page.find('[data-field="depth"]').text()).toContain('lean')
        expect(stages(page)).toEqual(['analyze', 'verify'])
        await queue(page).trigger('click')
        expect(last().depth).toBe('')
        await answer({})
        await depth(page, 'Full').trigger('click')
        expect(stages(page)).toEqual(['analyze', 'plan', 'verify'])
        await queue(page).trigger('click')
        expect(last().depth).toBe('full')
    })

    it('files a hotfix at priority 0 and says what it drops', async () => {
        const page = show({ routes: depths })
        await fill(page)
        await priorities(page)[2].trigger('click')
        await depth(page, 'Hotfix').trigger('click')
        expect(priorities(page).map((b) => [b.attributes('aria-pressed'), b.attributes('disabled') !== undefined])).toEqual(
            [0, 1, 2, 3, 4, 5].map((n) => [String(n === 0), true]),
        )
        expect(page.find('[data-field="priority"]').text()).toContain('drops the plan and the review and needs one test of the bug')
        await queue(page).trigger('click')
        expect(last()).toMatchObject({ depth: 'hotfix', priority: 0 })
        await answer({})
        // The person's own choice comes back with another route.
        await depth(page, 'Lean').trigger('click')
        expect(priorities(page)[2].attributes('aria-pressed')).toBe('true')
    })

    it('says at the route why a hotfix of T3 is refused', async () => {
        const page = show({ routes: depths })
        await fill(page)
        await depth(page, 'Hotfix').trigger('click')
        expect(page.find('[data-field="depth"]').text()).not.toContain('stops at T2')
        await button(page, 'T3').trigger('click')
        expect(page.find('[data-field="depth"]').text()).toContain('The hotfix route stops at T2.')
        await queue(page).trigger('click')
        await answer({ depth: 'Refused by Reel.' })
        expect(page.find('[data-field="depth"] .field-error').text()).toBe('Refused by Reel.')
    })
})
