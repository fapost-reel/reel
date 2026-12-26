import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Rail from './components/Rail.vue'
import { what, why } from './history'
import Waiting from './pages/Waiting.vue'
import type { Frame, Intervention, Proposal, WaitingItem, WaitingList } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/', props: {} }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    document.body.innerHTML = ''
})

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const proposal = (id: number, kind: Proposal['kind'], more: Partial<Proposal> = {}): Proposal => ({
    id, kind, run: 'r1', task: 'a', reason: 'it is safer', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z', answers: [],
    position: '', state: 'open', why: '', outcome: '', by: '', settledAt: null, ...more,
})
const item = (kind: WaitingItem['kind'], more: Partial<WaitingItem> = {}): WaitingItem => ({
    kind, run: 'r1', task: 'a', class: 'T1', need: '', reason: '', stage: 'implement', node: 'n1', stop: 7, at: '2026-01-01T11:00:00Z',
    questions: [], unreadable: '', asked: null, proposals: [], ...more,
})
const question = { id: 'q1', text: 'Which way?', options: ['short', 'long'], recommended: 'short', reason: 'less to break' }
const list = (more: Partial<WaitingList>): WaitingList => ({ important: [], rest: [], outdated: [], decided: [], ...more })
const show = (read: WaitingList) =>
    mount(Waiting, { props: { ...frame, list: read }, attachTo: document.body, global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])

describe('the list of what waits for the person', () => {
    it('says so when nothing does', () => {
        expect(show(list({})).text()).toContain('Nothing waits for you.')
    })

    it('fills a draft in, and sends what the person made of it', async () => {
        const draft = proposal(3, 'answer', { answers: [{ id: 'q1', choice: 'long' }] })
        const page = show(list({ rest: [item('question', { questions: [question], proposals: [draft] })] }))
        expect(page.text()).toContain('Draft by an agent (Claude Code)')
        const pressed = page.findAll('.option').map((o) => o.attributes('aria-pressed'))
        expect(pressed).toEqual(['false', 'true'])
        await page.find('input.own').setValue('short, but tested')
        await button(page, 'Send answer').trigger('click')
        expect(posted()).toEqual([['/projects/p/proposals/3/take', { answers: [{ id: 'q1', choice: 'short, but tested' }] }]])
    })

    it('answers without a draft on the run’s own address', async () => {
        const page = show(list({ rest: [item('question', { questions: [question] })] }))
        expect(page.text()).not.toContain('Draft by an agent')
        await button(page, 'Send answer').trigger('click')
        expect(posted()).toEqual([['/projects/p/runs/r1/answer', { node: 'n1', stop: 7, answers: [{ id: 'q1', choice: 'short' }] }]])
    })

    it('dismisses a draft', async () => {
        const page = show(list({ rest: [item('question', { questions: [question], proposals: [proposal(3, 'answer', { answers: [{ id: 'q1', choice: 'long' }] })] })] }))
        await button(page, 'Dismiss draft').trigger('click')
        expect(posted()).toEqual([['/projects/p/proposals/3/decline', {}]])
    })

    it('only leads to a design', () => {
        const page = show(list({ important: [item('gate', { run: 'r2', task: 'big' })] }))
        expect(page.find('a[href="/projects/p/runs/r2"]').text()).toBe('Read the design')
        expect(page.findAll('button').map((b) => b.attributes('aria-label'))).toEqual(['Copy the id big'])
    })

    it('names what a proposal on its own does', async () => {
        const page = show(list({
            rest: [
                item('proposal', { run: '', task: '', proposals: [proposal(4, 'autopilot', { run: '', task: '', position: 'free' })] }),
                item('proposal', { run: '', proposals: [proposal(5, 'close_task', { run: '' })] }),
                item('proposal', { proposals: [proposal(6, 'cancel_run')] }),
            ],
        }))
        await button(page, 'Turn the autopilot on — without stops').trigger('click')
        expect(button(page, 'Take a out of the queue')).toBeTruthy()
        expect(button(page, 'Cancel run r1 of a').classes()).toContain('danger')
        expect(posted()).toEqual([['/projects/p/proposals/4/take', {}]])
        expect(page.find('#proposal-4').exists()).toBe(true)
    })

    it('lets an outdated proposal only be dismissed', () => {
        const page = show(list({ outdated: [proposal(8, 'cancel_run', { why: 'The run has finished.' })] }))
        expect(page.text()).toContain('The run has finished.')
        expect(page.findAll('button:not([aria-label])').map((b) => b.text())).toEqual(['Dismiss'])
    })

    it('shows who proposed and who decided', () => {
        const page = show(list({ decided: [
            proposal(9, 'autopilot', { state: 'taken', outcome: 'as proposed', by: 'you', position: 'stops' }),
            proposal(10, 'answer', { state: 'taken', outcome: 'edited', by: 'you' }),
            proposal(11, 'merge', { state: 'refused', outcome: 'The run has moved on.', by: 'reel' }),
        ] }))
        const text = page.text()
        expect(text).toContain('proposed by an agent (Claude Code)')
        expect(text).toContain('taken by you')
        expect(text).toContain('taken by you, edited')
        expect(text).toContain('refused by Reel: The run has moved on.')
    })

    it('never renders an agent’s words as markup', () => {
        const words = '<img src=x onerror=alert(1)>'
        const page = show(list({
            rest: [item('question', { questions: [question], proposals: [proposal(3, 'answer', { reason: words, client: words, answers: [{ id: 'q1', choice: words }] })] })],
            outdated: [proposal(8, 'cancel_run', { reason: words, why: 'gone' })],
        }))
        expect(page.find('img').exists()).toBe(false)
        expect(page.text()).toContain(words)
        expect((page.find('input.own').element as HTMLInputElement).value).toBe(words)
    })
})

describe('the rail', () => {
    const rail = (waiting?: number) => mount(Rail, { props: { href: '/projects/p', waiting } })

    it('counts what waits, and shows nothing for none', () => {
        const entry = rail(3).find('a[aria-label="Waiting for you: 3"]')
        expect(entry.attributes('href')).toBe('/projects/p/waiting')
        expect(entry.find('.rail-count').text()).toBe('3')
        expect(rail(0).find('.rail-count').exists()).toBe(false)
        expect(rail(0).find('a[aria-label="Waiting for you"]').exists()).toBe(true)
    })
})

describe('a proposal in a run’s history', () => {
    const forge = { request: 'pull request' } as never
    const entry = (kind: string, by: string, reason: string): Intervention => ({ at: '', by, run: 'r1', stage: '', kind, choice: '', question: '', reason }) as unknown as Intervention

    it('is told in words', () => {
        expect(what(entry('proposal.made', 'agent', 'cancel_run: no need'), forge)).toBe('proposed to cancel the run')
        expect(why(entry('proposal.made', 'agent', 'cancel_run: no need'))).toBe('no need')
        expect(what(entry('proposal.taken', 'person', 'as proposed'), forge)).toBe('took the proposal')
        expect(what(entry('proposal.declined', 'person', ''), forge)).toBe('dismissed the proposal')
        expect(why(entry('proposal.declined', 'person', ''))).toBe('')
        expect(what(entry('proposal.refused', 'reel', 'gone'), forge)).toBe('refused the proposal')
        expect(what(entry('proposal.replaced', 'agent', '12'), forge)).toBe('replaced the proposal')
        expect(why(entry('proposal.replaced', 'agent', '12'))).toBe('')
    })
})
