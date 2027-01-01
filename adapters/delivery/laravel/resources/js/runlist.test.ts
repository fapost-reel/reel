import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import AppLayout from './components/AppLayout.vue'
import RunList from './components/RunList.vue'
import TaskRuns from './components/TaskRuns.vue'
import Project from './pages/Project.vue'
import type { Frame, Run, RunEntry, TaskRun } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
// A run that can be run again asks what holds its start; here nothing answers.
beforeEach(() => vi.stubGlobal('fetch', () => new Promise(() => {})))

const now = '2026-01-01T12:00:00Z'
const entry = (id: string, task: string, over: Partial<RunEntry> = {}): RunEntry => ({
    id, task, class: 'T1', mode: 'free', status: over.finished ? 'completed' : 'running', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: now, strip: ['done'], asksMerge: false, finished: false, ...over,
})
const runs = [
    entry('r1', 'alpha'),
    entry('r2', 'beta', { finished: true }),
    entry('r3', 'gamma', { status: 'completed', asksMerge: true }),
    entry('r4', 'delta', { status: 'cancelled', finished: true }),
]
// What was unfolded is kept by project while the window lives, so a test takes a project of its own.
let made = 0
const project = () => ({ id: 'p' + ++made, name: 'app', path: '/app' })
const list = (props: { current?: string; task?: string; runs?: RunEntry[]; of?: ReturnType<typeof project> } = {}) =>
    mount(RunList, { props: { project: props.of ?? project(), runs: props.runs ?? runs, current: props.current, task: props.task, now }, attachTo: document.body })
type List = ReturnType<typeof list>

const tasks = (of: { findAll: List['findAll'] }) => of.findAll('.run-task').map((t) => t.text())
const fold = (of: List) => of.find('button.runs-fold')
const marked = (of: { findAll: List['findAll'] }) => of.findAll('[aria-current]').map((a) => [a.find('.run-task').text(), a.attributes('aria-current')])

describe('the list of runs', () => {
    it('has what goes on or waits on top, and the finished folded under their count', async () => {
        const page = list()
        expect(tasks(page)).toEqual(['alpha', 'gamma'])
        expect(fold(page).text()).toBe('Finished 2')
        expect(fold(page).attributes('aria-expanded')).toBe('false')
        await fold(page).trigger('click')
        expect(fold(page).attributes('aria-expanded')).toBe('true')
        expect(tasks(page)).toEqual(['alpha', 'gamma', 'beta', 'delta'])
        await fold(page).trigger('click')
        expect(tasks(page)).toEqual(['alpha', 'gamma'])
    })

    it('keeps a run that waits for a person above the fold', () => {
        const page = list()
        expect(page.find('ul').findAll('.run-task').map((t) => t.text())).toContain('gamma')
        expect(page.text()).toContain('Waiting for you')
    })

    it('says the class before the steps of a row, and nothing while none is judged', () => {
        const steps = (of: List) => of.findAll('.run-steps').map((s) => [...s.element.children].map((c) => c.className + ' ' + c.textContent))
        expect(steps(list({ runs: [entry('r1', 'alpha', { class: 'T3' })] }))).toEqual([['run-class T3', 'strip ']])
        expect(steps(list({ runs: [entry('r1', 'alpha', { class: '' })] }))).toEqual([['strip ']])
    })

    it('has no button while nothing is finished', () => {
        expect(fold(list({ runs: [entry('r1', 'alpha')] })).exists()).toBe(false)
    })

    it('shows the open run though its group is folded', () => {
        const page = list({ current: 'r4', task: 'delta' })
        expect(tasks(page)).toEqual(['alpha', 'gamma', 'delta'])
        expect(marked(page)).toEqual([['delta', 'page']])
        expect(fold(page).attributes('aria-expanded')).toBe('false')
    })

    it('marks the row of the task whose earlier run is open', () => {
        const page = list({ current: 'r0', task: 'delta' })
        expect(tasks(page)).toEqual(['alpha', 'gamma', 'delta'])
        expect(marked(page)).toEqual([['delta', 'true']])
    })

    it('marks one row when the open run has its own beside the task\'s last', () => {
        const page = list({ current: 'r1', task: 'alpha', runs: [entry('r9', 'alpha'), entry('r1', 'alpha', { asksMerge: true })] })
        expect(marked(page)).toEqual([['alpha', 'page']])
        expect(page.findAll('.run-item')[1].attributes('aria-current')).toBe('page')
    })

    it('scrolls to the marked row when it appears', () => {
        const seen: Element[] = []
        const was = Element.prototype.scrollIntoView
        Element.prototype.scrollIntoView = function (this: Element) {
            seen.push(this)
        }
        try {
            const page = list({ current: 'r4', task: 'delta' })
            expect(seen).toEqual([page.find('[aria-current]').element])
        } finally {
            Element.prototype.scrollIntoView = was
        }
    })

    it('scrolls to it again when a narrow screen opens the list', async () => {
        const frame: Frame = {
            projects: [], project: project(), autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs, now,
        }
        const shell = mount(AppLayout, { props: { frame, connection: 'live', run: 'r4', task: 'delta' }, attachTo: document.body })
        const scrolled = vi.fn()
        shell.find('.runs [aria-current]').element.scrollIntoView = scrolled
        await shell.find('[aria-controls="side-list"]').trigger('click')
        await flushPromises()
        expect(scrolled).toHaveBeenCalledOnce()
    })

    it('stays unfolded when a visit makes it anew, in its own project alone', async () => {
        const of = project()
        const first = list({ of })
        await fold(first).trigger('click')
        first.unmount()
        expect(tasks(list({ of, current: 'r2', task: 'beta' }))).toEqual(['alpha', 'gamma', 'beta', 'delta'])
        expect(tasks(list())).toEqual(['alpha', 'gamma'])
    })

    it('has beside it, in the rail, the numbers the server counted', () => {
        const frame: Frame = {
            projects: [], project: project(), autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs, now, waitingCount: { runs: 4, queue: 2, specs: 0 },
        }
        const rail = mount(AppLayout, { props: { frame, connection: 'live' } }).find('.rail').text()
        expect(rail).toContain('4')
        expect(rail).toContain('2')
    })

    it('is told the task of the open run by the shell', () => {
        const frame: Frame = {
            projects: [], project: project(), autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs, now,
        }
        const shell = mount(AppLayout, { props: { frame, connection: 'live', run: 'r0', task: 'delta' } })
        expect(marked(shell.find('.runs'))).toEqual([['delta', 'true']])
    })
})

const of = (id: string, over: Partial<TaskRun> = {}): TaskRun => ({ id, status: 'cancelled', need: '', asksMerge: false, reason: '', createdAt: now, ...over })
const task = [
    of('r3', { status: 'running' }),
    of('r2', { status: 'completed', asksMerge: true }),
    of('r1', { status: 'failed', reason: 'out of attempts', createdAt: '2025-12-31T09:00:00Z' }),
]

describe('the runs of a task on the page of one', () => {
    const shown = (current: string, all = task) => mount(TaskRuns, { props: { runs: all, current, address: '/projects/p/runs/', now } })

    it('leads to every other run, and says which one this is', () => {
        const page = shown('r3')
        expect(page.find('summary').text()).toBe('3 runs')
        const rows = page.findAll('li')
        expect(rows.map((r) => r.find('.status').text())).toEqual(['Running', 'Waiting for you', 'Failed'])
        expect(rows[0].text()).toContain('this one')
        expect(rows[0].find('a').exists()).toBe(false)
        expect(rows.slice(1).map((r) => r.find('a').attributes('href'))).toEqual(['/projects/p/runs/r2', '/projects/p/runs/r1'])
        expect(rows[2].find('a').text()).toMatch(/^Open the run of \d+ \w{3}, \d\d:\d\d$/)
        expect(rows[2].text()).toContain('out of attempts')
    })

    it('never shows the need as the reason, and says of an unknown stop that why it stopped is not in the record', () => {
        const at = (id: string, need: string) => ({ ...task[0], id, status: 'waiting', need, reason: need })
        const rows = shown('r3', [at('r3', 'unknown'), at('r2', 'attempts')]).findAll('li')
        expect(rows[0].text()).toContain('Why it stopped: no data')
        expect(rows[0].find('.nod').attributes('title')).toBe('The record does not say why.')
        expect(rows[0].text()).not.toContain('unknown')
        expect(rows[1].text()).not.toContain('attempts')
        expect(rows[1].text()).not.toContain('Why it stopped')
    })

    it('says nothing of a task with one run', () => {
        expect(shown('r3', task.slice(0, 1)).find('details').exists()).toBe(false)
    })

    it('stands on the page of the run, whose task the list marks', () => {
        const run = {
            ...entry('r0', 'delta', { status: 'failed' }), runs: task, stages: [], sums: [], outside: [],
            times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, readAt: now, baseCommit: 'abc', cancelling: false, left: '',
            reach: 'merge', mergeSince: null, allowed: false, asked: null, merge: null, judged: null,
            criteria: { items: [], source: '', error: '' }, next: '', previous: '',
        } as unknown as Run
        const page = mount(Project, {
            props: {
                projects: [], project: project(), autopilot: { position: 'off', suspended: '', reach: 'merge' },
                runs, now, run, node: null, waiting: null,
                journal: { run: 'r0', events: [], cursor: 0, before: 0, older: false, replaced: false },
            },
        })
        expect(page.find('.task-runs summary').text()).toBe('3 runs')
        expect(page.findAll('.task-runs a').map((a) => a.attributes('href'))).toContain('/projects/' + page.props('project').id + '/runs/r3')
        expect(marked(page.find('.runs'))).toEqual([['delta', 'true']])
    })
})
