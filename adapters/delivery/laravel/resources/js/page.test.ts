import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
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
afterEach(() => (connection.state = 'live'))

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
    times: { workMs: 20_000, waitingMs: 30_000, running: false, unknown: 0 },
}
const waiting: Waiting = {
    need: 'question', reason: '', stage: 'analyze', error: '',
    questions: [{ id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: 'less to break' }],
}

const show = (props: object = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '' },
            runs: [], decided: [], decidedCount: 0, now: at(50), run, node: null, waiting,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
            ...props,
        },
    })

describe('the run page', () => {
    it('shows the route and what the run waits for, with no way to answer', () => {
        const page = show()
        expect(page.find('h1').text()).toBe('small-change')
        expect(page.text()).toContain('Waiting for you')
        expect(page.text()).toContain('Not verified')
        expect(page.text()).toContain('Not accepted yet')
        const dock = page.find('.dock')
        expect(dock.text()).toContain('Which way?')
        expect(dock.text()).toContain('Recommended: less to break')
        expect(dock.findAll('button')).toHaveLength(0)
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
        expect(show().text()).toContain('reel open')
    })

    it('has a page for a project without runs', () => {
        expect(show({ run: null, waiting: null }).text()).toContain('No runs yet')
    })
})
