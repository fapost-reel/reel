import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import { router } from '@inertiajs/vue3'
import type { State } from './live'
import Project from './pages/Project.vue'
import type { NodeBrief, Run, Stage, Sum, Waiting } from './types'

const connection = vi.hoisted(() => ({ state: 'live' as string, chosen: vi.fn() }))
vi.mock('./socket', () => ({ frameProps: [], choose: connection.chosen, useLive: () => ref(connection.state as State) }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
// A dock listens to the keys of the whole window.
enableAutoUnmount(afterEach)
afterEach(() => {
    connection.state = 'live'
    vi.mocked(router.post).mockReset()
})
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const press = (key: string, options: KeyboardEventInit = {}, target: EventTarget = document.body) =>
    target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...options }))

const tokens: Sum = { metric: 'tokens', unit: 'token', value: 1200, attempts: 1, missing: 0, running: 0, estimated: false }
const at = (seconds: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, seconds)).toISOString()
const node: NodeBrief = {
    id: 'n1', status: 'completed', from: '', wrote: 'questions', sums: [tokens], maxAttempts: 2,
    waits: [{ from: at(20), to: at(50), open: true, outcome: '' }],
    attempts: [{ id: 'a1', number: 1, status: 'completed', kind: '', sums: [tokens], span: { from: at(0), to: at(20), open: false, outcome: 'completed' } }],
}
const executor = { runtime: 'claude-code', provider: 'anthropic', model: 'sonnet' }
const stage = (name: string, nodes: NodeBrief[]): Stage => ({ name, reads: ['specification'], writes: 'report', executor, nodes })
const run: Run = {
    id: 'r1', task: 'small-change', class: 'T1', mode: 'manual', status: 'waiting', need: 'question', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at(0), strip: ['waiting', ''], baseCommit: 'abc', readAt: at(50),
    stages: [stage('analyze', [node]), stage('implement', [])], sums: [tokens],
    times: { workMs: 20_000, waitingMs: 30_000, running: false, unknown: 0 }, cancelling: false, left: '',
    reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null,
}
const waiting: Waiting = {
    need: 'question', reason: '', stage: 'analyze', error: '', node: 'n1', stop: 7, raised: '', higher: false,
    questions: [{ id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: 'less to break' }],
}

const show = (props: object = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], decided: [], decidedCount: 0, now: at(50), run, node: null, waiting,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
            ...props,
        },
    })

describe('the run page', () => {
    it('shows the route and what the run waits for, the recommended option chosen', () => {
        const page = show()
        expect(page.find('h1').text()).toBe('small-change')
        expect(page.text()).toContain('Waiting for you')
        expect(page.text()).toContain('Not verified')
        expect(page.text()).toContain('Not accepted yet')
        const dock = page.find('.dock')
        expect(dock.text()).toContain('Which way?')
        expect(dock.text()).toContain('Recommended: less to break')
        expect(dock.findAll('.option').map((b) => b.attributes('aria-pressed'))).toEqual(['true', 'false'])
        expect(dock.findAll('.btn.primary').map((b) => b.text())).toEqual(['Answer'])
        expect(page.find('.route').text()).toContain('implement')
        expect(page.find('.clip.waiting').exists()).toBe(true)
        expect(page.find('.route').text()).toContain('completed in 20s, waiting for you for 30s')
    })

    it('tells the live refresh of a node the person picks', async () => {
        const page = show()
        await page.findAll('.route button').find((b) => b.text() === 'analyze')!.trigger('click')
        expect(connection.chosen).toHaveBeenCalled()
    })

    it('says which stage has not started when it is chosen', async () => {
        const page = show()
        const button = page.findAll('.route button').find((b) => b.text().includes('implement'))!
        await button.trigger('click')
        expect(page.text()).toContain('implement has not started')
    })

    it('says since when it knows nothing, once the connection is lost', () => {
        connection.state = 'reconnecting'
        const page = show()
        expect(page.text()).toContain('Reconnecting. This is how things stood at')
        expect(page.find('.stale').exists()).toBe(true)
    })

    it('tells a page of an earlier start how to open again', () => {
        connection.state = 'restarted'
        expect(show().text()).toContain('Run reel serve to sign in again')
    })

    it('has a page for a project without runs', () => {
        expect(show({ run: null, waiting: null }).text()).toContain('No runs yet')
    })
})

const two: Waiting = {
    ...waiting,
    questions: [...waiting.questions, { id: 'q2', text: 'Which store?', options: ['sqlite', 'files', 'memory'], recommended: 'files', reason: 'no server' }],
}
const answered = (choices: string[]) => [
    '/projects/p/runs/r1/answer',
    { node: 'n1', stop: 7, answers: choices.map((choice, i) => ({ id: 'q' + (i + 1), choice })) },
]

describe('answering', () => {
    it('lets digits choose, question by question, and Enter answer all at once, once', async () => {
        show({ waiting: two })
        press('2')
        press('3')
        await nextTick()
        press('Enter')
        press('Enter')
        expect(sent()).toEqual([answered(['long', 'memory'])])
    })

    it('takes no key that is meant for something else', async () => {
        const page = show()
        const field = document.createElement('input')
        document.body.append(field)
        press('2', {}, field)
        press('Enter', {}, field)
        press('2', { metaKey: true })
        press('Enter', { repeat: true })
        press('Enter', { isComposing: true })
        press('9')
        await nextTick()
        expect(sent()).toEqual([])
        expect(page.find('.option[aria-pressed="true"]').text()).toContain('short')
        field.remove()
    })

    it('answers in the person\'s own words, by Enter in the line', async () => {
        const page = show()
        const own = page.find('input.own')
        await own.setValue('  neither, stop  ')
        expect(page.findAll('.option[aria-pressed="true"]')).toHaveLength(0)
        await own.trigger('keydown', { key: 'Enter' })
        expect(sent()).toEqual([answered(['neither, stop'])])
    })

    it('sends once however often the button is pressed, and keeps a refusal across refreshes', async () => {
        const page = show()
        const button = page.find('.dock .btn.primary')
        await button.trigger('click')
        await button.trigger('click')
        expect(sent()).toHaveLength(1)
        expect(button.attributes('disabled')).toBeDefined()
        const options = vi.mocked(router.post).mock.calls[0][2]!
        options.onError!({ action: 'The run has moved on.' })
        options.onFinish!({} as never)
        await page.setProps({ waiting: null, run: { ...run, status: 'running' } })
        expect(page.find('[role="alert"]').text()).toBe('The run has moved on.')
    })

    it('offers for each stop its own ways on', async () => {
        const buttons = (w: Partial<Waiting>) => {
            const page = show({ waiting: { ...waiting, questions: [], ...w } })
            return page.findAll('.dock button').map((b) => (b.classes('primary') ? '*' : '') + b.text())
        }
        for (const need of ['attempts', 'unknown', 'access']) expect(buttons({ need })).toEqual(['*Repeat', 'Close'])
        expect(buttons({ need: 'class', raised: 'T3' })).toEqual(['*Continue as T1', 'Close'])
        expect(buttons({ need: 'class', raised: 'T3', higher: true })).toEqual(['*Start again as T3', 'Continue as T1', 'Close'])
        expect(buttons({ need: 'verification' })).toEqual(['*Send back to implement', 'Verify again', 'Close'])
        expect(show({ waiting: { ...waiting, questions: [], need: 'verification' } }).text()).toContain('The verification did not pass.')
    })

    it('names the stop with each action', async () => {
        for (const [label, path, more] of [
            ['Send back to implement', 'rework', {}],
            ['Close', 'cancel', {}],
        ] as const) {
            vi.mocked(router.post).mockReset()
            const page = show({ waiting: { ...waiting, questions: [], need: 'verification' } })
            await page.findAll('.dock button').find((b) => b.text() === label)!.trigger('click')
            expect(sent()).toEqual([['/projects/p/runs/r1/' + path, { node: 'n1', stop: 7, ...more }]])
        }
    })
})

describe('a run', () => {
    const button = (page: ReturnType<typeof show>, text: string) => page.findAll('button').find((b) => b.text() === text)

    it('is cancelled from its header after a confirmation in place', async () => {
        const page = show()
        await button(page, 'Cancel run')!.trigger('click')
        expect(sent()).toEqual([])
        await button(page, 'Cancel the run')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/cancel', {}]])
        await page.setProps({ run: { ...run, status: 'running', cancelling: true }, waiting: null })
        expect(page.text()).toContain('Cancelling')
        expect(button(page, 'Cancel run')).toBeUndefined()
        await page.setProps({ run: { ...run, status: 'cancelled' } })
        expect(page.text()).not.toContain('Cancelling')
    })

    it('says that nothing was sent and what stayed in the checkout', () => {
        const done = { ...run, status: 'completed', left: 'the run sent nothing, so what it changed stays: a.go' }
        const page = show({ run: done, waiting: null })
        expect(page.text()).toContain('This route has no ship stage; nothing was sent.')
        expect(page.text()).toContain('In the checkout: the run sent nothing, so what it changed stays: a.go')
        const shipped = show({ run: { ...done, left: '', stages: [...run.stages, stage('ship', [])] }, waiting: null })
        expect(shipped.text()).not.toContain('nothing was sent')
        expect(shipped.text()).not.toContain('In the checkout')
    })

    it('shows no empty parts for the stage Reel carries out itself', async () => {
        const ship = { ...stage('ship', []), executor: { runtime: 'reel', provider: '', model: '' } }
        const page = show({ run: { ...run, stages: [...run.stages, ship] } })
        await page.findAll('.route button').find((b) => b.text().includes('ship'))!.trigger('click')
        expect(page.find('.node .pairs').text()).toContain('reel')
        expect(page.find('.node .pairs').text()).not.toContain('/')
    })
})

describe('a run whose merge is for the person', () => {
    const commit = 'f'.repeat(40)
    const done: Run = { ...run, status: 'completed', need: '', reach: 'merge', asksMerge: true, asked: { commit, number: 7, url: 'https://github.com/o/n/pull/7' } }
    const entry = (over: object) => ({ ...done, id: 'r1', ...over })
    const press = (page: ReturnType<typeof show>, text: string) => page.findAll('.dock button').find((b) => b.text() === text)!.trigger('click')

    it('asks with the pull request and the commit, and answers with what it showed', async () => {
        const page = show({ run: done, waiting: null, runs: [entry({})] })
        const dock = page.find('.dock')
        expect(dock.text()).toContain('The checks passed. Merge it?')
        expect(dock.text()).toContain(commit)
        expect(dock.find('a').attributes('href')).toBe('https://github.com/o/n/pull/7')
        expect(page.find('.run-item').text() + page.find('.run-item').html()).toContain('Waiting for you')
        const post = vi.mocked(router.post)
        post.mockClear()
        await press(page, 'Leave it open')
        post.mock.lastCall![2]!.onFinish!({} as never)
        await nextTick()
        await press(page, 'Merge')
        expect(post.mock.calls.map(([path, data]) => [path, data])).toEqual([
            ['/projects/p/runs/r1/merge', { commit, merge: false }],
            ['/projects/p/runs/r1/merge', { commit, merge: true }],
        ])
    })

    it('is not asked once it is answered', () => {
        const page = show({ run: { ...done, asked: null, asksMerge: false }, waiting: null, runs: [entry({ asked: null, asksMerge: false })] })
        expect(page.find('.dock').exists()).toBe(false)
        expect(page.find('.run-item').html()).not.toContain('Waiting for you')
    })
})
