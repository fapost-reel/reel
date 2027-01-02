import { DOMWrapper, enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import NodeAttempts from './components/NodeAttempts.vue'
import Rail from './components/Rail.vue'
import Flow from './pages/Flow.vue'
import type { FlowStage, FlowProps } from './flow'

vi.mock('./socket', () => ({ frameProps: [], reload: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn(), visit: vi.fn() },
}))
enableAutoUnmount(afterEach)
// Each press is answered at once, so that the next one is taken.
beforeEach(() => void vi.mocked(router.post).mockReset().mockImplementation((_path, _data, options) => void options?.onFinish?.({} as never)))

const frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-12-31T12:00:00Z',
}
const on = (model: string, provider = 'subscription') => ({ runtime: 'claude-code', provider, model })
const stage = (name: string, more: Partial<FlowStage> = {}): FlowStage =>
    ({ name, kind: 'stage', owner: 'Reel', executor: on('sonnet'), chosen: false, here: null, classes: [],
        every: more.executor ?? on('sonnet'), everyOwner: more.owner ?? 'Reel', ...more })
const flow = (more: Partial<FlowProps> = {}): FlowProps => ({
    providers: [
        { title: 'Claude', runtime: 'claude-code', provider: 'subscription', models: [{ name: 'opus', note: '' }, { name: 'sonnet', note: '' }, { name: 'fable', note: 'May use credits.' }] },
        { title: 'Second', runtime: 'claude-code', provider: 'second', models: [{ name: 'other-one', note: '' }] },
    ],
    general: null,
    conversations: null,
    classify: on('sonnet'),
    routes: [
        { class: '', stages: [stage('classify')], unshown: [] },
        {
            class: 'T3',
            stages: [stage('design', { owner: 'Project', executor: on('opus') }), stage('gate', { kind: 'gate', owner: '', executor: on('') }),
                stage('implement', { owner: 'Every', executor: on('fable'), chosen: true }), stage('ship', { kind: 'ship', owner: '', executor: { runtime: 'reel', provider: '', model: '' } })],
            unshown: [],
        },
    ],
    depth: 'full',
    memory: 'one',
    problem: '',
    broken: '',
    ...more,
})
const show = (more: Partial<FlowProps> = {}) => mount(Flow, { props: { ...frame, flow: flow(more) } })

async function press(page: VueWrapper, name: string) {
    const button = page.findAll('button').find((b) => b.text() === name)
    if (!button) throw new Error('no button ' + name)
    await button.trigger('click')
}
const block = (page: VueWrapper, name: string) => page.findAll('.flow-block').find((b) => b.find('.flow-name').text() === name)!
async function open(page: VueWrapper, name: string) {
    await block(page, name).find('button').trigger('click')
}
async function rows(page: VueWrapper, field: string) {
    if (page.find(field).attributes('aria-expanded') !== 'true') await page.find(field).trigger('click')
    return new DOMWrapper(page.find(field).element.parentElement!).findAll('[role="option"]')
}
async function put(page: VueWrapper, field: string, name: string) {
    await (await rows(page, field)).find((o) => o.text().startsWith(name))!.trigger('click')
}
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const post = (what: string, stageName: string, model: string, provider = 'subscription') =>
    ['/projects/p/flow/model', { for: what, stage: stageName, runtime: 'claude-code', provider, model }]

describe('the page Flow', () => {
    it('names on each block its model and whose it is', async () => {
        const page = show()
        await press(page, 'T3')
        expect(block(page, 'design').text()).toContain('opus')
        expect(block(page, 'design').text()).toContain('set by the project')
        expect(block(page, 'implement').text()).toContain('fable')
        expect(block(page, 'implement').text()).toContain('your choice for every class')
        expect(page.text()).toContain('Holds from the next stage that starts. A running stage finishes on its model.')
        for (const fixed of ['gate', 'ship']) expect(block(page, fixed).find('button').exists()).toBe(false)
    })

    it('offers the models of the chosen provider, and saves the choice of a stage', async () => {
        const page = show()
        await press(page, 'T3')
        await open(page, 'design')
        expect((await rows(page, '#stage-model')).map((o) => o.text())).toEqual(['opus', 'sonnet', 'fableMay use credits.', 'Other model…'])
        await put(page, '#stage-provider', 'Second')
        expect((await rows(page, '#stage-model')).map((o) => o.text())).toEqual(['other-one', 'Other model…'])
        await put(page, '#stage-model', 'other-one')
        expect(sent()).toEqual([post('stage', 'design', 'other-one', 'second')])
    })

    it('takes a name that is typed', async () => {
        const page = show()
        await press(page, 'T3')
        await open(page, 'design')
        await put(page, '#stage-model', 'Other model…')
        await page.find('#stage-name').setValue('claude-opus-4-1')
        await page.find('form').trigger('submit')
        expect(sent()).toEqual([post('stage', 'design', 'claude-opus-4-1')])
    })

    it('pins the model a stage already runs on by choosing its name', async () => {
        const page = show()
        await press(page, 'T3')
        await open(page, 'design')
        expect(page.find('#stage-model').text()).toContain('opus, set by the project')
        await put(page, '#stage-model', 'opus')
        expect(sent()).toEqual([post('stage', 'design', 'opus')])
    })

    it('gives a stage back to the template', async () => {
        const page = show()
        await press(page, 'T3')
        await open(page, 'implement')
        await press(page, 'Use the template')
        expect(sent()).toEqual([post('stage', 'implement', '')])
    })

    it('holds the general choices on the tab Process', async () => {
        const page = show({ general: on('opus') })
        await press(page, 'Process')
        await put(page, '#general-model', 'sonnet')
        await put(page, '#talk-model', 'fable')
        await put(page, '#set-depth', 'Lean')
        await put(page, '#set-conversations', 'A new one')
        await press(page, 'Take back all my models')
        expect(sent()).toEqual([
            post('general', '', 'sonnet'),
            post('conversations', '', 'fable'),
            ['/projects/p/settings/route_depth', { value: 'lean' }],
            ['/projects/p/settings/conversations', { value: 'new' }],
            ['/projects/p/flow/reset', {}],
        ])
    })

    it('says why the routes are not shown, and keeps the tab Process', async () => {
        const page = show({ routes: [], problem: 'The process cannot be read: bad YAML.' })
        expect(page.text()).toContain('bad YAML')
        await press(page, 'Process')
        expect(page.find('#general-model').exists()).toBe(true)
    })

    it('asks for a Conversations model where there is none to name for classify', async () => {
        const page = show({ routes: [], classify: on(''), problem: 'The process cannot be read: bad YAML.' })
        await press(page, 'Process')
        const row = page.find('#talk-model')
        expect(row.text()).toContain('Choose a model')
        expect(page.text()).not.toContain('As classify:')
    })

    it('saves the choice for the class that is open apart from that for every class', async () => {
        const page = show()
        await press(page, 'T3')
        await open(page, 'design')
        const headings = page.findAll('.flow-choice h4').map((h) => h.text())
        expect(headings).toEqual(['Only in T3', 'In every class'])
        await put(page, '#here-model', 'fable')
        await put(page, '#stage-model', 'sonnet')
        expect(sent()).toEqual([
            ['/projects/p/flow/model', { for: 'class', class: 'T3', stage: 'design', runtime: 'claude-code', provider: 'subscription', model: 'fable' }],
            post('stage', 'design', 'sonnet'),
        ])
    })

    it('has a route of a release with its own choice, and none where the process gives none', async () => {
        expect(show().findAll('button').map((b) => b.text())).not.toContain('Release')
        const routes = [...flow().routes, { class: 'release', unshown: [], stages: [stage('implement', { owner: 'Class', executor: on('opus'), every: on('sonnet'), everyOwner: 'Reel', here: on('opus'), classes: ['release'] })] }]
        const page = show({ routes })
        await press(page, 'Release')
        expect(block(page, 'implement').text()).toContain('your choice for a release')
        await open(page, 'implement')
        expect(page.findAll('.flow-choice h4')[0]!.text()).toBe('Only in a release')
        await press(page, 'Use the template')
        expect(sent()).toEqual([['/projects/p/flow/model', { for: 'class', class: 'release', stage: 'implement', runtime: 'claude-code', provider: 'subscription', model: '' }]])
    })

    it('says whose each model is, and which classes have a choice of their own', async () => {
        const own = (name: string, classes: string[]) => stage(name, { owner: 'Class', here: on('opus'), executor: on('opus'), every: on('sonnet'), everyOwner: 'General', classes })
        const routes = [{ class: 'T4', unshown: [], stages: [own('design', ['T4']), own('implement', ['T1', 'T4', 'release'])] }]
        const page = show({ routes })
        expect(block(page, 'design').text()).toContain('your choice for T4')
        await open(page, 'design')
        const every = () => page.find('[aria-labelledby="flow-every"]').text()
        expect(every()).toContain('T4 has a choice of its own.')
        expect(page.find('#stage-model').text()).toContain('sonnet, your general model')
        await open(page, 'implement')
        expect(every()).toContain('T1, T4 and a release have a choice of their own.')
    })

    it('has one choice on the route of a task with no class', async () => {
        const page = show()
        await press(page, 'No class')
        await open(page, 'classify')
        expect(page.find('#here-model').exists()).toBe(false)
        expect(page.findAll('.flow-choice h4')).toEqual([])
    })

    it('shows a choice for a stage off your depth, and takes it back', async () => {
        const routes = [{ class: 'T2', stages: [stage('implement')], unshown: [{ name: 'plan', executor: on('opus') }] }]
        const page = show({ routes })
        const row = page.find('.flow-unshown')
        expect(row.text().replace(/\s+/g, ' ')).toContain('Also chosen for T2, not in the route shown')
        expect(row.text()).toContain('plan')
        expect(row.text()).toContain('opus')
        await press(page, 'Use the template')
        expect(sent()).toEqual([['/projects/p/flow/model', { for: 'class', class: 'T2', stage: 'plan', runtime: 'claude-code', provider: 'subscription', model: '' }]])
    })

    it('has its section in the rail after Queue', () => {
        const rail = mount(Rail, { props: { href: '/projects/p', section: 'flow' } })
        const names = rail.findAll('a').map((a) => a.text())
        expect(names.indexOf('Flow')).toBe(names.indexOf('Queue') + 1)
    })

    it('says what the agent you talk with remembers, and why a change was refused', async () => {
        const page = show({ memory: 'new', depth: 'full' })
        await press(page, 'Process')
        expect(page.text().replace(/\s+/g, ' ')).toContain(
            'What the agent you talk with remembers. One for the whole task: the talk about the new task, its design and every later stage goes on as one, ' +
                'and Reel keeps what was said on this Mac until the task is over. A new one every time: it knows only what you agreed on before, and nothing said is kept.',
        )
        for (const [field, chosen, key, former] of [['#set-conversations', 'One for the whole task', 'conversations', 'A new one every time'], ['#set-depth', 'Lean', 'route_depth', 'Full']]) {
            await put(page, field!, chosen!)
            const options = vi.mocked(router.post).mock.lastCall![2]!
            options.onError!({ [key!]: 'refused: not that one' })
            options.onFinish!({} as never)
            await flushPromises()
            expect(page.find(field!).text()).toBe(former)
            expect(page.find('[role="alert"]').text()).toBe('not that one')
        }
    })

    it('is where a failed stage sends a person whose model is not offered', () => {
        const attempt = { id: 'a', number: 1, status: 'failed', requested: on('claude-nonsense-9'), model: '', runtimeVersion: '1', sums: [],
            failure: { kind: 'configuration', message: 'Claude does not offer you the model "claude-nonsense-9": choose another on the page Flow, then repeat the stage' } }
        const node = { attempts: [attempt], maxAttempts: 2, sums: [] } as never
        const link = mount(NodeAttempts, { props: { node, project: 'p' } }).find('a')
        expect([link.text(), link.attributes('href')]).toEqual(['Open Flow', '/projects/p/flow'])
    })
})
