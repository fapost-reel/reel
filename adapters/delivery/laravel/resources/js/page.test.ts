import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import { router } from '@inertiajs/vue3'
import type { ChannelMessage } from './channel'
import type { State } from './live'
import Artifact from './components/Artifact.vue'
import NodeInputs from './components/NodeInputs.vue'
import Project from './pages/Project.vue'
import Dropdown from './components/Dropdown.vue'
import { newer } from './typed'
import { forgeWords } from './forge'
import { what, why } from './history'
import { entries, text } from './journal'
import type { JournalEvent, Node, NodeBrief, OwnChecks, Run, Stage, Sum, Waiting } from './types'

const connection = vi.hoisted(() => ({ state: 'live' as string, chosen: vi.fn() }))
vi.mock('./socket', () => ({ frameProps: [], choose: connection.chosen, useLive: () => ref(connection.state as State) }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
// A dock listens to the keys of the whole window.
enableAutoUnmount(afterEach)
// A run that can be run again asks what holds its start; here nothing answers.
beforeEach(() => vi.stubGlobal('fetch', () => new Promise(() => {})))
afterEach(() => {
    connection.state = 'live'
    localStorage.clear()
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
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
}
const waiting: Waiting = {
    need: 'question', reason: '', stage: 'analyze', error: '', node: 'n1', stop: 7, raised: '', higher: false,
    questions: [{ id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: 'less to break' }],
}

const show = (props: object = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], now: at(50), run, node: null, waiting,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
            ...props,
        },
    })

/** Names why it is sent back, which every way back waits for. */
async function because(page: any, cause = 'wrong_result') {
    page.findAllComponents(Dropdown).find((d: any) => d.props('label') === 'Why it is sent back').vm.$emit('update:modelValue', cause)
    await nextTick()
}

/** The tab of the run the person looks at. */
const turn = (page: { findAll: (s: string) => { text: () => string; trigger: (e: string) => Promise<void> }[] }, name: string) =>
    page.findAll('.run-tab').find((b) => b.text() === name)!.trigger('click')

describe('the run page', () => {
    it('shows the route and what the run waits for, the recommended option chosen', async () => {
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
        expect(page.find('.flow-block.waiting').text()).toContain('waiting 30s')
        await page.findAll('.route .seg button').find((b) => b.text() === 'Timeline')!.trigger('click')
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

    it('says why it does not load anew while a person types', () => {
        connection.state = 'reconnecting'
        newer.value = true
        const page = show()
        expect(page.text()).toContain('once what you typed is sent or cleared')
        expect(page.text()).not.toContain('This is how things stood at')
        newer.value = false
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
        const page = show({ waiting: two })
        // The questions are on a tab that is not shown yet: no key answers what nobody sees.
        press('2')
        press('Enter')
        expect(sent()).toEqual([])
        await turn(page, 'Your decision')
        press('2')
        press('3')
        await nextTick()
        press('Enter')
        press('Enter')
        expect(sent()).toEqual([answered(['long', 'memory'])])
    })

    it('takes no key that is meant for something else', async () => {
        const page = show()
        await turn(page, 'Your decision')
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
        for (const need of ['attempts', 'unknown', 'access']) expect(buttons({ need })).toEqual(['*Repeat', 'Cancel the run'])
        expect(buttons({ need: 'class', raised: 'T3' })).toEqual(['*Continue as T1', 'Cancel the run'])
        expect(buttons({ need: 'class', raised: 'T3', higher: true })).toEqual(['*Start again as T3', 'Continue as T1', 'Cancel the run'])
        expect(buttons({ need: 'verification' })).toEqual(['Why is it sent back?', '*Send back to implement', 'Verify again', 'Cancel the run'])
        expect(show({ waiting: { ...waiting, questions: [], need: 'verification' } }).text()).toContain('The verification did not pass.')
    })

    it('marks the tab that asks by a sign and in words, not by colour alone', () => {
        const tabs = show().findAll('.run-tab').map((b) => [b.text(), b.attributes('aria-label'), b.find('.icon').exists()])
        expect(tabs).toEqual([['Stages and journal', undefined, false], ['Artifacts', undefined, false], ['Your decision', 'Your decision, waits for you', true]])
    })

    it('marks the first tab while a message to the team waits for a word', () => {
        const marks = (state?: ChannelMessage['state']) => {
            const ask: ChannelMessage | null = state
                ? { seq: 41, moment: 'opened', state, text: '', channel: 'backend', team: 'Acme', as: 'Olena', place: '', private: false, shared: false, at: at(20), link: '', why: '', looked: false }
                : null
            const channel = { ask, sent: [], read: true, replies: 0, more: false, lastReply: null, reactions: [], unread: '', unreadAt: null }
            return !!show({ run: { ...run, channel } }).find('.run-tab').attributes('aria-label')
        }
        expect([marks('asks'), marks('failed'), marks('unknown'), marks('sending'), marks()]).toEqual([true, true, true, false, false])
    })

    it('keeps the cause through a refresh of the same stop, and asks anew at another', async () => {
        const stopped: Waiting = { ...waiting, questions: [], need: 'verification' }
        const page = show({ waiting: stopped })
        const back = () => page.findAll('.dock button').find((b) => b.text() === 'Send back to implement')!.attributes('disabled')
        await because(page)
        await page.setProps({ waiting: { ...stopped } })
        expect(back()).toBeUndefined()
        await page.setProps({ waiting: { ...stopped, stop: 8 } })
        expect(back()).toBeDefined()
    })

    it('names the stop with each action', async () => {
        for (const [label, path, more] of [
            ['Send back to implement', 'rework', { cause: 'wrong_result' }],
            ['Verify again', 'repeat', {}],
        ] as const) {
            vi.mocked(router.post).mockReset()
            const page = show({ waiting: { ...waiting, questions: [], need: 'verification' } })
            if (path === 'rework') await because(page)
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
    const done: Run = { ...run, status: 'completed', need: '', reach: 'merge', asksMerge: true, asked: { commit, number: 7, url: 'https://github.com/o/n/pull/7', version: { known: true, file: '', old: '', new: '' }, updated: false } }
    const entry = (over: object) => ({ ...done, id: 'r1', ...over })
    const press = (page: ReturnType<typeof show>, text: string) => page.findAll('.dock button').find((b) => b.text() === text)!.trigger('click')

    it('asks with the pull request and the commit, and answers with what it showed', async () => {
        const page = show({ run: done, waiting: null, runs: [entry({})] })
        const dock = page.find('.dock')
        expect(dock.text()).toContain('The checks passed. Merge it?')
        expect(dock.text()).not.toContain('Version')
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

    it('names what was left to CI, when something was', () => {
        const ask = (left: string[] | null) => show({ run: { ...done, mode: 'free', asked: { ...done.asked!, left } }, waiting: null, runs: [entry({})] }).find('.dock')
        const some = ask(['go: tests (go test), packages example.com/x/cmd/bar', 'risk test: a_test.go'])
        expect(some.text()).toContain('The checks passed. Not all of them ran here. Merge it?')
        expect(some.findAll('li').map((l) => l.text())).toEqual(['go: tests (go test), packages example.com/x/cmd/bar', 'risk test: a_test.go'])
        expect(ask(null).findAll('li')).toEqual([])
    })

    it('says why it waits where Reel did not check the work itself', () => {
        const ask = (own: OwnChecks | null, left: string[] | null = null, mode = 'stop') =>
            show({ run: { ...done, mode, own, asked: { ...done.asked!, left } }, waiting: null, runs: [entry({})] }).find('.dock').text()
        const why = 'Reel merges by itself only what it checked itself, and a green CI does not say what it ran.'
        for (const [own, lack] of [
            [{ known: true, ran: false, without: null }, 'Reel ran none of its own'],
            [{ known: true, ran: true, without: ['dart', 'jvm'] }, 'Reel does not run those of dart, jvm'],
            [{ known: false, ran: false, without: null }, 'Reel cannot tell whether it ran its own'],
        ] as [OwnChecks, string][]) {
            expect(ask(own)).toContain(`The checks on GitHub passed, but ${lack}. Merge it?`)
            expect(ask(own)).toContain(why)
        }
        expect(ask({ known: true, ran: false, without: null }, ['go: tests'])).toContain('but Reel ran none of its own. Merge it?')
        expect(ask(null)).toContain('The checks passed. Merge it?')
        expect(ask(null)).not.toContain(why)
        // Without stops it is asked for the version alone, and merges by itself what it did not check.
        expect(ask({ known: true, ran: false, without: null }, null, 'free')).not.toContain(why)
    })

    it('says that the version is raised, from what to what, or that Reel cannot tell', () => {
        const ask = (version: { known: boolean; file: string; old: string; new: string }) =>
            show({ run: { ...done, mode: 'free', asked: { ...done.asked!, version } }, waiting: null, runs: [entry({})] }).find('.dock')
        const raised = ask({ known: true, file: 'package.json', old: '1.4.0', new: '1.5.0' })
        expect(raised.text()).toContain('The checks passed. This raises the version. Merge it?')
        expect(raised.findAll('dt').map((d) => d.text())).toContain('Version')
        expect(raised.text()).toContain('package.json: 1.4.0 → 1.5.0')
        const unknown = ask({ known: false, file: '', old: '', new: '' })
        expect(unknown.text()).toContain('The checks passed. Reel cannot tell whether this raises the version. Merge it?')
        expect(unknown.findAll('dt').map((d) => d.text())).not.toContain('Version')
    })

    it('is not asked once it is answered', () => {
        const page = show({ run: { ...done, asked: null, asksMerge: false }, waiting: null, runs: [entry({ asked: null, asksMerge: false })] })
        expect(page.find('.dock').exists()).toBe(false)
        expect(page.find('.run-item').html()).not.toContain('Waiting for you')
    })
})

describe('a run of another route', () => {
    const stop = (more: Partial<Waiting>) => show({ waiting: { ...waiting, need: 'class', questions: [], stage: 'plan', ...more } }).find('.dock')

    it('says whether the class is raised or lowered, and why', () => {
        const lower = stop({ raised: 'T1', higher: true, lower: true, why: 'one file and a test' })
        expect(lower.text()).toContain('plan asks to lower the class of the task to T1.')
        expect(lower.text()).toContain('one file and a test')
        expect(lower.findAll('button').map((b) => b.text())).toEqual(['Start again as T1', 'Continue as T1', 'Cancel the run'])
        expect(stop({ raised: 'T3', stage: 'implement' }).text()).toContain('implement raised the class of the task to T3.')
    })

    it('offers three ways out of a review that found a P0 or a P1', async () => {
        const dock = show({ waiting: { ...waiting, need: 'review', reason: 'review', questions: [], stage: 'review-standards' } }).find('.dock')
        expect(dock.text()).toContain('A review found a P0 or a P1.')
        expect(dock.findAll('button').map((b) => [b.text(), b.classes('primary')])).toEqual([
            ['Why is it sent back?', false], ['Send back to implement', true], ['Review again', false], ['Cancel the run', false],
        ])
        // Nothing is chosen for the person, and the way back waits for the word.
        const back = () => dock.findAll('button')[1]
        expect(back().attributes('disabled')).toBeDefined()
        await because(dock, 'missing_part')
        await back().trigger('click')
        vi.mocked(router.post).mock.lastCall![2]!.onFinish!({} as never)
        await nextTick()
        await dock.findAll('button')[2].trigger('click')
        expect(sent()).toEqual([
            ['/projects/p/runs/r1/rework', { node: 'n1', stop: 7, cause: 'missing_part' }],
            ['/projects/p/runs/r1/repeat', { node: 'n1', stop: 7 }],
        ])
    })

    it('says the depth, what it was lowered from and that it has no class', () => {
        const page = show({ run: { ...run, class: '', depth: 'lean', lowered: { from: 'T2', reason: 'one file' } }, waiting: null })
        expect(page.find('h1 ~ .tag').text()).toBe('no class yet')
        expect(page.findAll('.tag').map((t) => t.text())).toContain('lean')
        expect(page.text()).toContain('lowered from T2: one file')
        expect(show().text()).not.toContain('lowered from')
    })

    it('shows a stage the run before did as done there, not as not started', async () => {
        const taken = { ...stage('analyze', []), before: true }
        const page = show({ run: { ...run, stages: [taken, stage('implement', [])] }, waiting: null })
        const [first, second] = page.findAll('.route .flow-block')
        expect(first.text()).toContain('from the run before')
        expect(first.find('.sr').text()).not.toBe('')
        expect(first.text()).not.toContain('not started')
        expect(second.text()).toContain('Pending')
        await first.find('.row-button').trigger('click')
        expect(page.find('.node').text()).toContain('analyze was done in the run before')
    })
})

describe('a run held by a red check', () => {
    const stop = (more: Partial<Waiting>) => show({ waiting: { ...waiting, questions: [], need: 'verification', stage: 'verify', ...more } })
    const buttons = (page: ReturnType<typeof show>) => page.findAll('.dock .actions button').map((b) => (b.classes('primary') ? '*' : '') + b.text())

    it('puts the way on that can help first, and says why', () => {
        const old = stop({ fresh: 'old' })
        expect(buttons(old)).toEqual(['*Continue on fresh main', 'Send back to implement', 'Verify again', 'Cancel the run'])
        expect(old.text()).toContain('These checks are red without your change too. Sending it back will not mend them. Once the default branch is mended, continue on it.')
        const author = stop({ fresh: 'author' })
        expect(buttons(author)).toEqual(['*Continue on fresh main', 'Send back to implement', 'Verify again', 'Cancel the run'])
        expect(author.text()).toContain('The author found nothing to repair. If the fault is elsewhere, mend it on the default branch, then continue on it.')
        const offered = stop({ fresh: 'offered' })
        expect(buttons(offered)).toEqual(['*Send back to implement', 'Continue on fresh main', 'Verify again', 'Cancel the run'])
        expect(offered.text()).not.toContain('default branch')
        expect(buttons(stop({ fresh: '' }))).toEqual(['*Send back to implement', 'Verify again', 'Cancel the run'])
        // Never two main buttons, whatever else is not proven.
        expect(buttons(stop({ fresh: 'old', unproven: [{ what: 'the page', why: 'no browser' }] })).filter((b) => b.startsWith('*'))).toEqual(['*Continue on fresh main'])
    })

    it('names the stop, and says what is prepared until the answer', async () => {
        const page = stop({ fresh: 'old' })
        await page.findAll('.dock .actions button')[0].trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/fresh', { node: 'n1', stop: 7 }]])
        expect(page.find('.dock [role="status"]').text()).toBe('Preparing a tree on the fresh default branch')
        expect(page.findAll('.dock .actions button').every((b) => b.attributes('disabled') !== undefined)).toBe(true)
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ action: 'Nothing was done. The default branch has nothing new since this run began.' })
        options.onFinish!({} as never)
        await nextTick()
        expect(page.find('.dock [role="status"]').exists()).toBe(false)
        expect(page.find('[role="alert"]').text()).toContain('nothing new since this run began')
    })

    it('links the two runs, and marks what was taken from the one before', () => {
        const carried: NodeBrief = { ...node, wrote: 'change', carried: true, attempts: [], waits: [], sums: [] }
        const page = show({ waiting: null, run: { ...run, status: 'running', continues: 'r0', stages: [stage('implement', [carried]), { ...stage('review', []), before: true }, stage('verify', [])] } })
        expect(page.find('a[href="/projects/p/runs/r0"]').text()).toBe('Open the earlier run')
        const blocks = page.findAll('.route .flow-block').map((b) => b.text())
        expect(blocks[0]).toContain('from the run before')
        expect(blocks[1]).toContain('from the run before')
        expect(blocks[2]).not.toContain('from the run before')
    })

    it('links a resolution and the run whose conflict it resolves, and claims no same change', () => {
        const later = show({ waiting: null, run: { ...run, status: 'running', resolves: 'r0' } })
        expect(later.find('a[href="/projects/p/runs/r0"]').text()).toBe('Open the earlier run')
        expect(later.text()).toContain('resolves a conflict in the pull request of an earlier one')
        expect(later.text()).not.toContain('the same change')
        const earlier = show({ waiting: null, run: { ...run, status: 'completed', resolved_by: 'r2' } })
        expect(earlier.find('a[href="/projects/p/runs/r2"]').text()).toBe('Open that run')
        const entry = { at: at(1), by: 'reel', stage: '', kind: 'conflict', question: '', choice: 'resolve', reason: 'aaa bbb', for: '' }
        expect(why(entry)).toBe('')
        const opened: JournalEvent = { seq: 1, type: 'pull.opened', actor: 'reel', at: at(1), stage: '', attempt: '', reason: 'https://x/1' } as never
        const told = (resolves: boolean) => text(entries([opened], { stages: [], history: [], root: '/w', repairs: 2, forge: forgeWords(), resolves })[0].parts)
        expect(told(true)).toBe('Reel sent the resolution into the pull request: https://x/1')
        expect(told(false)).toBe('Reel opened the pull request: https://x/1')
    })

    it('says why it was sent back, and reads a return that names nothing', () => {
        const entry = { at: at(1), by: 'person', stage: '', kind: 'gate', question: '', choice: 'answered', reason: 'Use files.', for: '' }
        expect(why({ ...entry, cause: 'other_approach' })).toBe('Another approach is wanted: Use files.')
        expect(why({ ...entry, kind: 'rework', reason: '', cause: 'failed_check' })).toBe('A check failed')
        expect(why({ ...entry, kind: 'rework', reason: '' })).toBe('No reason named')
        // The journal says it once, on the row of the decision.
        const record = (seq: number, type: string, reason: string) => ({ seq, type, actor: 'person', reason, at: at(1), node: 'n1', attempt: '' }) as JournalEvent
        const about = { stages: [], history: [{ ...entry, kind: 'rework', reason: '', cause: 'missing_part' }], root: '', repairs: 2, forge: forgeWords() }
        const told = entries([record(1, 'decision.rework', 'rework'), record(2, 'stage.sent_back', 'missing_part')], about).map((e) => text(e.parts))
        expect(told.filter((line) => line.includes('A part is missing'))).toEqual(['You sent the change back: A part is missing'])
    })

    it('tells it in the history and the journal', () => {
        const at = '2026-01-01T12:00:00Z'
        const entry = { at, by: 'person', stage: 'verify', kind: 'fresh_base', question: 'Continue on a newer commit of the default branch?', choice: 'continue', reason: 'd'.repeat(40), for: '' }
        expect(what(entry, forgeWords()) + ': ' + why(entry)).toBe('continued the run on a newer commit: ddddddd')
        const event = (seq: number, type: string, reason: string, node = '', actor = 'reel') => ({ seq, type, actor, reason, at, node, attempt: '' }) as JournalEvent
        const about = { stages: [stage('implement', [{ ...node, carried: true, attempts: [] }])], history: [entry], root: '', repairs: 2, forge: forgeWords() }
        const told = entries([event(1, 'decision.fresh_base', 'continue', '', 'person'), event(2, 'artifact.published', 'change', 'n1'), event(3, 'node.completed', 'carried from n0', 'n1')], about).map((e) => text(e.parts))
        expect(told).toContain('You continued the run on a newer commit: ddddddd')
        expect(told).toContain('implement: the change was taken from the run before')
    })
})

describe('the kinds of a node', () => {
    it('are named in words', () => {
        const input = { id: 'i', kind: 'plan_check', digest: '0123456789', text: '', error: '', gone: false, truncated: false, binary: false, size: 1, pull: null }
        const artifact = mount(Artifact, { props: { artifact: input } })
        expect(artifact.find('h3').text()).toContain('plan check')
        const inputs = mount(NodeInputs, { props: { node: { inputs: [input], attempts: [], executor, instructionVersion: '' } as unknown as Node, baseCommit: 'abc' } })
        expect(inputs.find('dt').text()).toBe('plan check')
    })
})
