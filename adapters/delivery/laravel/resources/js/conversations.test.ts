import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Conversations from './pages/Conversations.vue'
import { daemon, socket, Socket } from './testterminal'
import type { ConversationRow, Frame, Spent, WaitingList } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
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
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const empty: WaitingList = { important: [], rest: [], outdated: [], decided: [] }
const row = (name: string, more: Partial<ConversationRow> = {}): ConversationRow => ({
    name, previous: '', continuedIn: '', live: false, startedAt: '2026-01-01T10:00:00Z', endedAt: '2026-01-01T10:30:00Z',
    end: 'closed', continue: false, why: '', cost: 0.42, links: [], ...more,
})
const show = (sessions: ConversationRow[] = [], more: { spent?: Spent; unavailable?: string } = {}) =>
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
        expect(page.text()).toContain('Nothing waits for you.')
        await button(page, 'Start a conversation')!.trigger('click')
        expect(page.text()).toContain('Starting the agent.')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { continue: '' }]])
        expect(socket().url).toContain('/terminals/t1')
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
        expect(socket().closed).toBe(true)
        expect(page.find('.screen').exists()).toBe(false)
    })

    it('links what the agent acted on', () => {
        const page = show([row('dialog-a', {
            links: [{ kind: 'task', task: 'filed', run: '' }, { kind: 'run', task: 'a', run: 'r1' }, { kind: 'proposal', task: '', run: '' }],
        })])
        expect(page.findAll('.talk-row a').map((a) => [a.text(), a.attributes('href')])).toEqual([
            ['Task filed', '/projects/p/queue'],
            ['Run of a', '/projects/p/runs/r1'],
            ['A proposal', '/projects/p/waiting'],
        ])
    })

    it('sums the cost of the last 30 days apart from runs', () => {
        const page = show([row('dialog-a')], { spent: { usd: 1.75, counted: 4, missing: 1 } })
        expect(page.text()).toContain('$1.75')
        expect(page.text()).toContain('1 with no data')
        expect(page.text()).toContain('estimate, apart from runs')
    })
})
