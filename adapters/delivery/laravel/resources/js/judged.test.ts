import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Dock from './components/Dock.vue'
import Project from './pages/Project.vue'
import type { Run, Waiting } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => vi.mocked(router.visit).mockReset())

const executor = { runtime: 'claude-code', provider: 'anthropic', model: 'sonnet' }
const stage = (name: string, writes = '') => ({ name, writes, reads: [], executor, nodes: [] })
const run = (more: Partial<Run> = {}): Run => ({
    id: 'r2', task: 'a', class: 'T1', mode: 'manual', status: 'running', need: '', reason: '', evaluation: 'not_verified', acceptance: 'pending',
    createdAt: '2026-01-01T12:00:00Z', strip: [], asksMerge: false, baseCommit: 'abc', readAt: '2026-01-01T12:00:00Z',
    stages: [stage('analyze', 'specification'), stage('implement', 'change')], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 },
    cancelling: false, left: '', reach: 'pull_request', mergeSince: null, allowed: false, asked: null, merge: null,
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '', ...more,
})
const show = (more: Partial<Run> = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'pull_request' },
            runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
            run: run(more), node: null, waiting: null, journal: { run: 'r2', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
    })
const said = (more: Partial<Run> = {}) => show(more).find('.judged').text()

describe('the class of a run', () => {
    it('is said with the reason and with who chose it', () => {
        const judged = (by: 'agent' | 'person' | 'file', cls = 'T1') => ({ judged: { class: cls, reason: 'one word changes', by } })
        expect(said(judged('agent'))).toContain('Class T1: one word changes')
        expect(said(judged('agent'))).toContain('judged by the agent')
        expect(said(judged('person'))).toContain('chosen by you')
        expect(said(judged('file'))).toContain("set in the task's file")
    })

    it('that was raised later is told as the first one', () => {
        expect(said({ class: 'T2', judged: { class: 'T1', reason: 'one word', by: 'agent' } })).toContain('At first T1: one word')
    })

    it('links back to the run that judged it', () => {
        const page = show({ previous: 'r1', judged: { class: 'T1', reason: 'one word', by: 'agent' } })
        expect(page.find('.judged a').attributes('href')).toBe('/projects/p/runs/r1')
    })

    it('is not explained for a task that came with it', () => {
        expect(show({ stages: [stage('implement', 'change')], criteria: { items: ['One'], source: 'brief', error: '' } }).find('.judged').text()).not.toContain('Class T1')
    })
})

describe('the criteria of a run', () => {
    const items = (n: number) => Array.from({ length: n }, (_, i) => 'Criterion ' + (i + 1))

    it('are listed with where they stand, as text', () => {
        const page = show({ criteria: { items: ['<img src=x>'], source: 'specification', error: '' } })
        expect(page.find('.judged li').text()).toBe('<img src=x>')
        expect(page.find('.judged img').exists()).toBe(false)
        expect(page.find('.judged').text()).toContain('from the specification')
        expect(page.find('.judged details').exists()).toBe(false)
    })

    it('are folded away when there are many', () => {
        const page = show({ criteria: { items: items(9), source: 'brief', error: '' } })
        expect(page.find('.judged details summary').text()).toContain('9 criteria')
        expect(page.findAll('.judged li')).toHaveLength(9)
    })

    it('say why there are none', () => {
        const none = (source: 'specification' | 'design' | '', stages = [stage('analyze', 'specification')]) => said({ stages, criteria: { items: [], source, error: '' } })
        expect(none('')).toContain('The analysis writes the criteria.')
        expect(none('specification')).toContain('The specification names no criteria.')
        expect(none('', [stage('design', 'design')])).toContain('The design writes the criteria.')
        expect(none('design')).toContain('The design names no criteria.')
        expect(none('', [stage('implement', 'change')])).toContain('The brief names no criteria: its goal is what the work is verified against.')
    })

    it('show nothing for a run with no class whose brief states none', () => {
        const page = show({ class: '', stages: [stage('classify', 'classification')] })
        expect(page.find('.judged').exists()).toBe(false)
    })

    it('say that a file cannot be read', () => {
        expect(said({ criteria: { items: [], source: 'specification', error: 'The criteria cannot be read.' } })).toContain('The criteria cannot be read.')
        expect(said({ criteria: { items: [], source: 'specification', error: 'The criteria cannot be read.' } })).not.toContain('names no criteria')
    })
})

describe('a run that another replaced', () => {
    const banner = (more: Partial<Run>) => show({ status: 'superseded', next: 'r3', ...more }).find('.superseded')

    it('says so and leads to the next one', () => {
        expect(banner({ class: '' }).text()).toContain('This run judged the class. The work goes on in the next run.')
        expect(banner({}).text()).toContain('Another run goes on with this work.')
        expect(banner({}).find('a').attributes('href')).toBe('/projects/p/runs/r3')
    })

    it('takes an open page along, once', async () => {
        const page = show({ class: '', status: 'waiting' })
        await page.setProps({ run: run({ class: '', status: 'superseded', next: 'r3' }) })
        await page.setProps({ run: run({ class: '', status: 'superseded', next: 'r3' }) })
        expect(vi.mocked(router.visit).mock.calls).toEqual([['/projects/p/runs/r3']])
    })

    it('stays when the person opened it, or when it had a class', async () => {
        const opened = show({ class: '', status: 'superseded', next: 'r3' })
        await opened.setProps({ run: run({ class: '', status: 'superseded', next: 'r3' }) })
        const classed = show({ status: 'waiting' })
        await classed.setProps({ run: run({ status: 'superseded', next: 'r3' }) })
        expect(router.visit).not.toHaveBeenCalled()
    })
})

describe('the word on the class of a run with none', () => {
    const waiting = (more: Partial<Waiting> = {}): Waiting => ({
        need: 'class', reason: 'class', stage: 'classify', node: 'n1', stop: 7, raised: 'T1', higher: true, why: 'one word changes',
        classes: ['T0', 'T1', 'T2'], questions: [], error: '', ...more,
    })
    const dock = (more: Partial<Waiting> = {}) => mount(Dock, { props: { waiting: waiting(more), runClass: '', busy: false } })
    const buttons = (page: ReturnType<typeof dock>) => page.findAll('button').map((b) => b.text())

    it('offers the judged class first, then every other one with a route', async () => {
        const page = dock()
        expect(page.text()).toContain('The agent judges this task T1.')
        expect(page.text()).toContain('one word changes')
        expect(buttons(page)).toEqual(['Go on as T1', 'Start as T0', 'Start as T2', 'Cancel the run'])
        expect(page.findAll('.btn.primary').map((b) => b.text())).toEqual(['Go on as T1'])
        await page.find('.btn.primary').trigger('click')
        await page.findAll('button')[2].trigger('click')
        expect(page.emitted('act')).toEqual([
            ['class', { node: 'n1', stop: 7, class: 'T1' }],
            ['class', { node: 'n1', stop: 7, class: 'T2' }],
        ])
    })

    it('says that the judged class has no route, with no main button', () => {
        const page = dock({ raised: 'T3', higher: false })
        expect(page.text()).toContain('There is no route for T3 in this project yet, so nothing was started. Choose another class or cancel the run.')
        expect(buttons(page)).toEqual(['Start as T0', 'Start as T1', 'Start as T2', 'Cancel the run'])
        expect(page.findAll('.btn.primary')).toHaveLength(0)
    })

    it('leaves only the way out when the class cannot be read', () => {
        const page = dock({ raised: '', classes: [], error: 'The classification cannot be read.' })
        expect(buttons(page)).toEqual(['Cancel the run'])
        expect(page.text()).not.toContain('Continue as')
    })
})
