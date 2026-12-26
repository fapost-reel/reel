import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Conversations from './pages/Conversations.vue'
import { daemon, socket, Socket } from './testterminal'
import type { ConversationRow, Frame, Proposal, Spent, WaitingItem, WaitingList } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn(), reload: vi.fn() },
    usePage: () => ({ url: '/', props: {} }),
}))
vi.mock('./components/Terminal.vue', () => ({ default: { template: '<div class="screen"></div>' } }))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
})

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], now: '2026-01-01T12:00:00Z',
}
const empty: WaitingList = { important: [], rest: [], outdated: [], decided: [] }
const row = (name: string, more: Partial<ConversationRow> = {}): ConversationRow => ({
    name, previous: '', continuedIn: '', live: false, startedAt: '2026-01-01T10:00:00Z', endedAt: '2026-01-01T10:30:00Z',
    end: 'closed', continue: false, why: '', cost: 0.42, links: [], ...more,
})
const show = (sessions: ConversationRow[] = [], more: { spent?: Spent; unavailable?: string; list?: WaitingList } = {}) =>
    mount(Conversations, {
        props: { ...frame, sessions, list: empty, spent: { usd: 0, counted: 0, missing: 0 }, unavailable: '', ...more },
        attachTo: document.body,
        global: { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } },
    })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)
const posted = (asked: { path: string; init: RequestInit }[]) => asked.map((a) => [a.path, JSON.parse(a.init.body as string)])

describe('the page of a project’s conversations', () => {
    it('says that there is none yet, with nothing waiting beside, and starts one', async () => {
        const asked = daemon(async () => ({ id: 't1', talk: 'dialog-a', error: '' }))
        const page = show()
        expect(page.text()).toContain('No conversations yet')
        expect(page.find('#proposals').exists()).toBe(false)
        await button(page, 'Start a conversation')!.trigger('click')
        expect(page.text()).toContain('Starting the agent.')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { continue: '' }]])
        expect(socket().url).toContain('/terminals/t1')
    })

    it('shows what an agent proposed, and not what waits without a proposal', () => {
        const stop = (task: string, proposals: Proposal[] = []): WaitingItem => ({
            kind: 'stop', run: 'r-' + task, task, class: 'T1', need: 'stopped', reason: '', stage: 'implement', node: 'n1', stop: 1,
            at: '2026-01-01T11:00:00Z', questions: [], unreadable: '', asked: null, proposals,
        })
        const gate: WaitingItem = { ...stop('designed'), kind: 'gate', need: 'gate' }
        const bare = show([], { list: { ...empty, important: [gate], rest: [stop('bare')] } })
        expect(bare.find('#proposals').exists()).toBe(false)
        expect(bare.text()).not.toContain('designed')
        expect(bare.text()).not.toContain('bare')
        bare.unmount()

        const moot: Proposal = {
            id: 6, kind: 'cancel_run', run: 'r-proposed', task: 'proposed', reason: 'it is moot', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z',
            answers: [], position: '', state: 'open', why: '', outcome: '', by: '', settledAt: null,
        }
        const page = show([], { list: { ...empty, important: [gate], rest: [stop('bare'), stop('proposed', [moot])] } })
        const beside = page.find('#proposals')
        expect(beside.text()).toContain('it is moot')
        expect(beside.findAll('.waits')).toHaveLength(1)
        expect(page.text()).not.toContain('designed')
        expect(page.text()).not.toContain('bare')
    })

    it('says in place of the terminal why none can be opened', async () => {
        daemon(async () => ({ id: '', error: 'A conversation of this project is open in another tab.' }))
        const page = show()
        await button(page, 'Start a conversation')!.trigger('click')
        await flushPromises()
        expect(page.find('[role="alert"]').text()).toContain('A conversation of this project is open in another tab.')
        expect(Socket.all).toHaveLength(0)
    })

    it('has its start off where this Reel holds no conversation, and says why', () => {
        const page = show([], { unavailable: 'This data directory shows a demo.' })
        expect(button(page, 'Start a conversation')!.attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('This data directory shows a demo.')
    })

    it('goes on with a past one, or says why it cannot', async () => {
        const asked = daemon(async () => ({ id: 't2', talk: 'dialog-c', error: '' }))
        const page = show([
            row('dialog-b', { continue: true }),
            row('dialog-a', { why: 'It was continued in a later conversation.', continuedIn: 'dialog-b', cost: null, end: 'cut off' }),
        ])
        const rows = page.findAll('.talk-row')
        expect(rows).toHaveLength(2)
        expect(rows[1].text()).toContain('It was continued in a later conversation.')
        expect(rows[1].text()).toContain('cut off')
        expect(rows[1].find('.nod').exists()).toBe(true)
        expect(rows[1].findAll('button')).toHaveLength(0)
        expect(rows[0].text()).toContain('$0.42')
        expect(rows[0].text()).toContain('estimated')
        await rows[0].find('button').trigger('click')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { continue: 'dialog-b' }]])
    })

    it('offers no other one while an agent works here', async () => {
        daemon(async () => ({ id: 't1', talk: 'dialog-n', error: '' }))
        const page = show([row('dialog-b', { continue: true })])
        await button(page, 'Start a conversation')!.trigger('click')
        await flushPromises()
        socket().accept()
        socket().tell({ type: 'started' })
        await flushPromises()
        expect(page.find('.talk-row button').attributes('disabled')).toBeDefined()
        await button(page, 'End the conversation')!.trigger('click')
        await flushPromises()
        // The end is the daemon's to say: the page asked for it.
        expect(socket().closed).toBe(false)
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        expect(page.text()).toContain('The conversation ended.')
    })

    it('links what the agent acted on', () => {
        const page = show([row('dialog-a', {
            links: [{ kind: 'task', task: 'filed', run: '' }, { kind: 'run', task: 'a', run: 'r1' }, { kind: 'proposal', task: '', run: '' }],
        })])
        expect(page.findAll('.talk-row a').map((a) => [a.text(), a.attributes('href')])).toEqual([
            ['Task filed', '/projects/p/queue'],
            ['Run of a', '/projects/p/runs/r1'],
            ['A proposal', '/projects/p/conversations#proposals'],
        ])
    })

    it('sums the cost of the last 30 days apart from runs', () => {
        const page = show([row('dialog-a')], { spent: { usd: 1.75, counted: 4, missing: 1 } })
        expect(page.text()).toContain('$1.75')
        expect(page.text()).toContain('1 with no data')
        expect(page.text()).toContain('estimate, apart from runs')
    })
})

const alive = (more: Partial<NonNullable<ConversationRow['alive']>> = {}): ConversationRow['alive'] => ({
    attached: false, aloneEndsAt: '2026-01-01T13:00:00', endsAt: '2026-01-01T15:00:00', spent: 0.3, ...more,
})
const live = (name: string, more: Partial<NonNullable<ConversationRow['alive']>> = {}) =>
    row(name, { live: true, end: '', endedAt: null, cost: null, alive: alive(more) })

/** A page whose conversation is under way, under the name dialog-n. */
async function talking(sessions: ConversationRow[] = []) {
    const asked = daemon(async () => ({ id: 't1', talk: 'dialog-n', error: '' }))
    const page = show(sessions)
    await button(page, 'Start a conversation')!.trigger('click')
    await flushPromises()
    socket().accept()
    socket().tell({ type: 'started' })
    await flushPromises()
    return { asked, page }
}

describe('a conversation that lives without its page', () => {
    it('asks nothing before the page goes, and Close and another project leave it running', async () => {
        const { asked, page } = await talking()
        const leaving = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(leaving)
        expect(leaving.defaultPrevented).toBe(false)
        await button(page, 'Close')!.trigger('click')
        expect(socket().closed).toBe(true)
        await button(page, 'Start a conversation')!.trigger('click')
        await flushPromises()
        socket().accept()
        await page.setProps({ project: { id: 'q', name: 'other', path: '/other' } })
        expect(socket().closed).toBe(true)
        expect(asked.map((a) => a.path)).toEqual(['/projects/p/conversations/talk', '/projects/p/conversations/talk'])
    })

    it('says of a live one whether it has a page, when it ends and what it cost, and opens or ends it', async () => {
        const asked = daemon(async () => ({ id: 't2', talk: 'dialog-a', error: '' }))
        const page = show([live('dialog-a'), live('dialog-b', { attached: true, aloneEndsAt: null, spent: null })])
        const [alone, elsewhere] = page.findAll('.talk-row')
        expect(alone.text()).toContain('No page: it ends at 13:00 unless you open it')
        expect(alone.text()).toContain('Ends at 15:00 at the latest')
        expect(alone.text()).toContain('$0.30 so far')
        expect(elsewhere.text()).toContain('Open in another tab')
        expect(elsewhere.find('.nod').exists()).toBe(true)
        await alone.findAll('button').find((b) => b.text() === 'Open')!.trigger('click')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { attach: 'dialog-a' }]])
        expect(socket().url).toContain('/terminals/t2')
        await elsewhere.findAll('button').find((b) => b.text() === 'End')!.trigger('click')
        await flushPromises()
        expect(asked[1].path).toBe('/projects/p/conversations/dialog-b/end')
        expect(socket().closed).toBe(false)
    })

    it('says that another tab took it, takes it back only at a press', async () => {
        const { asked, page } = await talking()
        socket().tell({ type: 'taken' })
        socket().drop()
        await flushPromises()
        expect(page.text()).toContain('Another tab opened this conversation.')
        expect(page.text()).not.toContain('Reel stopped the agent')
        expect(Socket.all).toHaveLength(1)
        await button(page, 'Open here')!.trigger('click')
        await flushPromises()
        expect(posted(asked.slice(1))).toEqual([['/projects/p/conversations/talk', { attach: 'dialog-n' }]])
        expect(Socket.all).toHaveLength(2)
    })

    it('says that a broken connection leaves it running, and offers it again', async () => {
        const { page } = await talking()
        socket().drop()
        await flushPromises()
        expect(page.text()).toContain('The connection broke. The conversation goes on without a page.')
        expect(page.text()).not.toContain('Reel stopped the agent')
        expect(button(page, 'Open again')).toBeDefined()
    })
})
