import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { router } from '@inertiajs/vue3'
import JournalRaw from './components/JournalRaw.vue'
import Project from './pages/Project.vue'
import { runExecution } from './status'
import type { JournalEvent, Proposal, Run, Stage, Waiting } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
// A run that can be run again asks what holds its start; here nothing answers.
beforeEach(() => vi.stubGlobal('fetch', () => new Promise(() => {})))
afterEach(() => vi.mocked(router.post).mockReset())

const at = '2026-01-01T12:00:00Z'
const stages = [{ name: 'implement', reads: [], writes: 'change', executor: { runtime: '', provider: '', model: '' }, nodes: [] }] as Stage[]
const run: Run = {
    id: 'r1', task: 'add-csv-export', class: 'T2', mode: 'manual', status: 'running', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at, strip: ['running'], baseCommit: 'abc', readAt: at,
    stages, sums: [], times: { workMs: 0, waitingMs: 0, running: true, unknown: 0 }, cancelling: false, left: '', judged: null,
    criteria: { items: [], source: '', error: '' }, next: '', previous: '', reach: 'merge', mergeSince: null, allowed: false,
    asked: null, asksMerge: false, merge: null, pause: null, stoppable: null, stopped: null, held: false,
}
const waiting = (part: Partial<Waiting>): Waiting => ({
    need: '', reason: '', stage: 'implement', error: '', node: 'n1', stop: 3, raised: '', higher: false, questions: [], ...part,
})
const show = (ran: Partial<Run> = {}, waits: Partial<Waiting> | null = null) =>
    mount(Project, {
        attachTo: document.body,
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], now: at, run: { ...run, ...ran }, node: null, waiting: waits && waiting(waits),
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
    })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])

describe('a pause', () => {
    it('is asked with a reason, after a word of confirmation', async () => {
        const page = show()
        await button(page, 'Pause')!.trigger('click')
        expect(page.text()).toContain('Pause when implement has finished?')
        await page.find('input[aria-label="Why the run is paused"]').setValue('the API')
        await button(page, 'Pause the run')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/pause', { why: 'the API' }]])
    })

    it('that is only asked for is not called a pause', async () => {
        const page = show({ pause: { by: 'you', at, why: '', honoured: false } })
        expect(page.text()).toContain('Pause requested. implement finishes first.')
        expect(page.find('.run-status').text()).toContain('Running')
        expect(page.text()).not.toContain('Paused')
        await button(page, 'Take it back')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/resume', {}]])
    })

    it('is resumed beside what the run is, at the stop that was shown', async () => {
        const page = show({ status: 'waiting', need: 'paused', pause: { by: 'you', at, why: '', honoured: true } }, { need: 'paused' })
        await page.findAll('.run-status button').find((b) => b.text() === 'Resume')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/resume', { node: 'n1', stop: 3 }]])
    })

    it('asked for behind a question is taken back there', async () => {
        const page = show({ status: 'waiting', need: 'answer', pause: { by: 'you', at, why: '', honoured: false } }, { need: 'answer' })
        expect(page.find('.run-status').text()).toContain('Pauses after your answer.')
        await button(page, 'Take the pause back')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/resume', {}]])
    })

    it('of a run in a tree of its own does not hold the project folder', () => {
        const waits: Partial<Run> = { inCheckout: true, status: 'waiting', need: 'paused', pause: { by: 'you', at, why: '', honoured: true } }
        expect(show(waits, { need: 'paused' }).text()).toContain('The project folder stays taken by it.')
        const fix = show({ ...waits, inCheckout: false }, { need: 'paused' }).text()
        expect(fix).not.toContain('stays taken')
        expect(fix).toContain('Your project folder is free.')
    })

    it('that an agent asked is not called yours', () => {
        const page = show({ status: 'waiting', need: 'paused', pause: { by: 'agent', client: 'Claude Code', at, why: '', honoured: true } }, { need: 'paused' })
        expect(page.text()).toContain('An agent in Claude Code, ')
        expect(page.text()).not.toContain('You, ')
    })

    it('is quiet: nothing is asked of the person', async () => {
        const page = show(
            { status: 'waiting', need: 'paused', pause: { by: 'you', at, why: 'the API decision', honoured: true } },
            { need: 'paused' },
        )
        expect(page.text()).toContain('Paused before implement')
        expect(page.text()).toContain('the API decision')
        expect(page.text()).not.toContain('Waiting for you')
        expect(page.find('.run-status .tone-wait').exists()).toBe(false)
        await button(page, 'Resume')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/resume', { node: 'n1', stop: 3 }]])
        expect(runExecution('waiting', 'paused')).toMatchObject({ label: 'Paused', tone: 'quiet' })
    })

    it('that was asked for is told beside a question', () => {
        const page = show({ status: 'waiting', need: 'attempts', pause: { by: 'you', at, why: '', honoured: false } }, { need: 'attempts' })
        expect(page.text()).toContain('A pause is requested: after your answer the run pauses.')
    })
})

describe('a stop of a stage', () => {
    const node = { id: 'n1', stage: 'implement', status: 'running', from: '', inputs: [], output: null, executor: stages[0].executor, instructionVersion: '', maxAttempts: 2, attempts: [], sums: [] }

    it('names the attempt, and is called stopping until the process has ended', async () => {
        const page = show({ stoppable: { attempt: 'a1', node: 'n1', asked: false } })
        await page.setProps({ node })
        await button(page, 'Stop this stage')!.trigger('click')
        await page.find('input[aria-label="Why the stage is stopped"]').setValue('parser')
        await button(page, 'Stop the stage')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/stop', { attempt: 'a1', why: 'parser' }]])
        await page.setProps({ run: { ...run, stoppable: { attempt: 'a1', node: 'n1', asked: true } } })
        expect(page.text()).toContain('Stopping')
        expect(page.text()).not.toContain('Stopped')
        expect(button(page, 'Stop this stage')).toBeUndefined()
    })

    it('that has ended says who and why, and offers to run it again', async () => {
        const page = show({ status: 'waiting', need: 'stopped', stopped: { by: 'you', at, why: 'it was rewriting the parser' } }, { need: 'stopped' })
        expect(page.text()).toContain('You stopped implement.')
        expect(page.text()).toContain('it was rewriting the parser')
        await button(page, 'Run it again')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/repeat', { node: 'n1', stop: 3 }]])
    })

    it('left a process that may run, and says so', () => {
        const page = show({ status: 'waiting', need: 'unknown' }, { need: 'unknown', reason: 'the process of a lost attempt may still run', stillRuns: true })
        expect(page.text()).toContain('Its process may still be running, so nothing new was started in the same files.')
    })
})

describe('a held merge', () => {
    it('is a request until GitHub has been asked', () => {
        const node = { id: 'n5', stage: 'ship', status: 'completed', from: '', inputs: [], executor: stages[0].executor, instructionVersion: '', maxAttempts: 1, attempts: [], sums: [],
            output: { id: 'o', kind: 'pull_request', digest: 'd', size: 1, text: '', error: '', truncated: false, binary: false, gone: false,
                pull: { url: 'u', number: 1, branch: 'b', commit: 'c', local: false, leftOut: [], version: { known: true, file: '', old: '', new: '' } } } }
        const page = show({ status: 'completed', held: true, mergeSince: at })
        return page.setProps({ node }).then(() => {
            expect(page.text()).toContain('You asked not to merge. Asking GitHub how the pull request stands.')
            expect(page.text()).not.toContain('Not merged')
            expect(button(page, 'Do not merge')).toBeUndefined()
            const left = (reason: string) => page.setProps({ run: { ...run, status: 'completed', merge: { merged: false, reason, left: 1 } } }).then(() => page.text())
            return left('you held it').then((text) => {
                expect(text).toContain('Not merged: you held it')
                return left('it may have been merged: you held it, and GitHub could not be asked').then((unknown) => {
                    expect(unknown).toContain('It may have been merged: you held it')
                    expect(unknown).not.toContain('Not merged')
                })
            })
        })
    })
})

describe('the journal', () => {
    const tone = (reason: string) => {
        const event = { seq: 1, type: 'run.waiting', actor: 'reel', at, node: '', attempt: '', reason } as JournalEvent
        return mount(JournalRaw, { props: { events: [event], stages, older: false, live: true } }).find('.event-type').classes()
    }
    it('says a pause without the colour of waiting', () => {
        expect(tone('paused')).not.toContain('tone-wait')
        expect(tone('stopped')).toContain('tone-wait')
    })
})

describe('a task whose run ended without its work', () => {
    it.each(['cancelled', 'failed'])('is run again from the page of its %s run', async (status) => {
        const page = show({ status, mode: 'stops' })
        await button(page, 'Run again')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs', { task: 'add-csv-export' }]])
        expect(page.text()).toContain('Starting.')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ start: 'The run of b works in the checkout.' })
        options.onFinish!({} as never)
        await page.vm.$nextTick()
        expect(page.find('.run-status [role="alert"]').text()).toBe('The run of b works in the checkout.')
    })

    it('is not run again from a run that worked, goes on, or has one after it', () => {
        for (const status of ['completed', 'running', 'superseded', 'waiting']) expect(button(show({ status }), 'Run again')).toBeUndefined()
        const later = { id: 'r2', status: 'running', need: '', reason: '', createdAt: '2026-01-02T12:00:00Z', asksMerge: false }
        expect(button(show({ status: 'cancelled', runs: [later] }), 'Run again')).toBeUndefined()
        // A small fix ran in a tree of its own.
        expect(button(show({ status: 'cancelled', fix: true }), 'Run again')).toBeUndefined()
    })
})

describe('what an agent proposes about a run', () => {
    const made = (kind: Proposal['kind'], more: Partial<Proposal> = {}): Proposal => ({ id: 7, kind, run: 'r1', task: 'add-csv-export', reason: 'it is moot', client: 'Claude Code', madeAt: at, answers: [], position: '', ...more })
    const asks = { status: 'waiting', need: 'question' }
    const questions = [{ id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: '' }]
    const over = () => { vi.mocked(router.post).mock.lastCall![2]!.onFinish!({} as never) }

    it('stands on its own page with a button of its own, also while the run works', async () => {
        const page = show()
        expect(button(page, 'Your decision')).toBeUndefined()
        await page.setProps({ proposals: [made('cancel_run')] })
        expect(page.find('.run-tab.asks').text()).toBe('Your decision')
        expect(page.find('#proposal-7').text()).toContain('it is moot')
        await page.find('#proposal-7').findAll('button').find((b) => b.text() === 'Cancel the run of add-csv-export')!.trigger('click')
        await page.find('#proposal-7').findAll('button').find((b) => b.text() === 'Cancel the run')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/proposals/7/take', {}]])
    })

    it('fills the question with its draft, and sends what the person made of it', async () => {
        const page = show(asks, { need: 'question', questions })
        await page.setProps({ proposals: [made('answer', { answers: [{ id: 'q1', choice: 'long' }] })] })
        expect(page.findAll('.option').map((o) => o.attributes('aria-pressed'))).toEqual(['false', 'true'])
        expect(page.find('#proposal-7').text()).toContain('An agent drafted the answer (Claude Code)')
        await page.find('input.own').setValue('short, but tested')
        await button(page, 'Answer')!.trigger('click')
        expect(sent()).toEqual([['/projects/p/proposals/7/take', { answers: [{ id: 'q1', choice: 'short, but tested' }] }]])
        over()
        await page.vm.$nextTick()
        await button(page, 'Dismiss the draft')!.trigger('click')
        expect(sent()[1]).toEqual(['/projects/p/proposals/7/decline', {}])
    })

    it('does not take the place of what the person typed', async () => {
        const page = show(asks, { need: 'question', questions })
        await page.find('input.own').setValue('my own way')
        await page.setProps({ proposals: [made('answer', { answers: [{ id: 'q1', choice: 'long' }] })] })
        expect((page.find('input.own').element as HTMLInputElement).value).toBe('my own way')
    })

    it('about something else leaves the question the person’s own', async () => {
        const page = show(asks, { need: 'question', questions })
        await page.setProps({ proposals: [made('cancel_run')] })
        await button(page, 'Answer')!.trigger('click')
        expect(sent()[0][0]).toBe('/projects/p/runs/r1/answer')
    })
})

it('what a run says of itself stands together over the tabs, and nothing stands there when it says nothing', () => {
    const page = show({ status: 'superseded', next: 'r2', left: 'a changed file' })
    const block = page.get('.run-said')
    expect(block.findAll('.banner')).toHaveLength(2)
    expect(block.element.nextElementSibling!.classList).toContain('run-tabs')
    page.unmount()
    // The stylesheet hides the empty block, which takes room else.
    expect(show().get('.run-said').element.matches(':empty')).toBe(true)
})
