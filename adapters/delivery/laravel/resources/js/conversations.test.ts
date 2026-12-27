import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { router } from '@inertiajs/vue3'
import Conversations from './pages/Conversations.vue'
import { daemon, socket, Socket } from './testterminal'
import { moment } from './format'
import type { ConversationRow, Frame, Spent } from './types'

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
const row = (name: string, more: Partial<ConversationRow> = {}): ConversationRow => ({
    name, previous: '', continuedIn: '', live: false, startedAt: '2026-01-01T10:00:00Z', endedAt: '2026-01-01T10:30:00Z',
    end: 'closed', continue: false, why: '', cost: 0.42, links: [], ...more,
})
const show = (sessions: ConversationRow[] = [], more: { spent?: Spent; unavailable?: string } = {}) =>
    mount(Conversations, {
        props: { ...frame, sessions, spent: { usd: 0, counted: 0, missing: 0 }, unavailable: '', ...more },
        attachTo: document.body,
        global: { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } },
    })
type Page = ReturnType<typeof show>
/** Asks for the closed ones beside those that are open. */
async function closedToo(page: Page) {
    await page.find('.talks-new .menu-button').trigger('click')
    await page.find('[role="menuitem"]').trigger('click')
}
/** Opens the three dots of a row and gives what stands behind them. */
async function more(page: Page, at: number) {
    await page.findAll('.talk-row')[at].find('.menu-button').trigger('click')
    return page.findAll('[role="menuitem"]')
}
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)
const posted = (asked: { path: string; init: RequestInit }[]) => asked.map((a) => [a.path, JSON.parse(a.init.body as string)])

describe('the page of a project’s conversations', () => {
    it('says that there is none yet, and starts one', async () => {
        const asked = daemon(async () => ({ id: 't1', talk: 'dialog-a', error: '' }))
        const page = show()
        expect(page.text()).toContain('No conversations yet')
        await button(page, 'New conversation')!.trigger('click')
        expect(page.text()).toContain('Starting the agent.')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { continue: '' }]])
        expect(socket().url).toContain('/terminals/t1')
    })

    it('says in place of the terminal why none can be opened', async () => {
        daemon(async () => ({ id: '', error: 'A conversation of this project is open in another tab.' }))
        const page = show()
        await button(page, 'New conversation')!.trigger('click')
        await flushPromises()
        expect(page.find('[role="alert"]').text()).toContain('A conversation of this project is open in another tab.')
        expect(Socket.all).toHaveLength(0)
    })

    it('has its start off where this Reel holds no conversation, and says why', () => {
        const page = show([], { unavailable: 'This data directory shows a demo.' })
        expect(button(page, 'New conversation')!.attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('This data directory shows a demo.')
    })

    it('goes on with a past one, or says why it cannot', async () => {
        const asked = daemon(async () => ({ id: 't2', talk: 'dialog-c', error: '' }))
        const page = show([
            row('dialog-b', { continue: true }),
            row('dialog-a', { why: 'It was continued in a later conversation.', continuedIn: 'dialog-b', cost: null, end: 'cut off' }),
        ])
        await closedToo(page)
        const rows = page.findAll('.talk-pick')
        expect(rows).toHaveLength(2)
        const main = page.find('.talks-main')
        await rows[1].trigger('click')
        expect(rows[1].attributes('aria-current')).toBe('true')
        expect(main.text()).toContain('It was continued in a later conversation.')
        expect(main.text()).toContain('cut off')
        expect(main.find('.nod').exists()).toBe(true)
        expect(button(page, 'Continue')).toBeUndefined()
        await rows[0].trigger('click')
        expect(main.text()).toContain('$0.42 estimated')
        // To look at a past one starts no agent.
        expect(asked).toEqual([])
        await button(page, 'Continue')!.trigger('click')
        await flushPromises()
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { continue: 'dialog-b' }]])
    })

    it('ends the one held here from its menu, and says so once the daemon does', async () => {
        const { asked, page } = await talking([live('dialog-n')])
        expect(router.reload).toHaveBeenCalled()
        expect(page.find('.talk-row').text()).toContain('Open here')
        expect(page.find('.talk-pick').attributes('aria-current')).toBe('true')
        expect(page.find('.talks-main .actions').findAll('button')).toHaveLength(0)
        await (await more(page, 0)).at(-1)!.trigger('click')
        await flushPromises()
        expect(asked[1].path).toBe('/projects/p/conversations/dialog-n/end')
        expect(page.find('[role="menu"]').exists()).toBe(false)
        // The end is the daemon's to say: the page asked for it.
        expect(socket().closed).toBe(false)
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        expect(page.text()).toContain('The conversation ended.')
    })

    it('gives up a start that has not come yet', async () => {
        daemon(() => new Promise(() => {}))
        const page = show()
        await button(page, 'New conversation')!.trigger('click')
        expect(button(page, 'New conversation')!.attributes('disabled')).toBeDefined()
        await button(page, 'Cancel')!.trigger('click')
        expect(page.text()).toContain('No conversations yet')
    })

    it('keeps the closed ones out of sight until they are asked for', async () => {
        const page = show([live('dialog-n'), row('dialog-a'), row('dialog-b')])
        expect(page.findAll('.talk-row')).toHaveLength(1)
        await closedToo(page)
        expect(page.findAll('.talk-row')).toHaveLength(3)
        expect(page.find('.talks-past h2').text()).toBe('Closed')
        const none = show([row('dialog-a')])
        expect(none.findAll('.talk-row')).toHaveLength(0)
        expect(none.text()).toContain('No open conversation')
    })

    it('is known by the tasks its agent acted on, with the day in the tooltip', () => {
        const on = (...tasks: string[]) => ({ links: tasks.map((task) => ({ kind: 'task' as const, task, run: '' })) })
        const page = show([{ ...live('dialog-n'), ...on('a', 'a', 'b', 'c') }, live('dialog-m')])
        const [some, none] = page.findAll('.talk-pick')
        expect(some.find('b').text()).toBe('a, b +1')
        expect(some.attributes('title')).toContain('Started ')
        expect(none.find('b').text()).toBe('New conversation')
    })

    it('is known by what the person first said until its agent takes a task', () => {
        const task = { links: [{ kind: 'task' as const, task: 'faster-search', run: '' }] }
        const said = live('dialog-n', { topic: 'Search is slow, where do we begin?' })
        const [talks, took] = show([said, { ...said, ...task, name: 'dialog-m' }]).findAll('.talk-pick')
        expect(talks.find('b').text()).toBe('Search is slow, where do we begin?')
        expect(took.find('b').text()).toBe('faster-search')
        expect(took.attributes('title')).toContain('Search is slow, where do we begin?')
    })

    it('calls a closed one with no task by the day it began', async () => {
        const page = show([row('dialog-a')])
        await page.find('.talks-new .menu button').trigger('click')
        await page.find('[role="menuitem"]').trigger('click')
        expect(page.find('.talk-pick b').text()).toBe(moment('2026-01-01T10:00:00Z'))
    })

    it('says by the icon alone whether the agent works or waits for an answer', () => {
        const page = show([live('dialog-n', { waits: true }), live('dialog-m')])
        const [asks, works] = page.findAll('.talk-pick')
        expect(asks.find('.sr').text()).toContain('Waits for your answer')
        expect(asks.attributes('title')).toContain('Waits for your answer')
        expect(works.find('.sr').text()).toContain('The agent works')
        expect(asks.element.children).toHaveLength(1)
        expect(asks.find('.tone-wait').exists()).toBe(true)
        expect(works.find('.tone-wait').exists()).toBe(false)
    })

    it('links what the agent acted on, behind the three dots', async () => {
        const page = show([row('dialog-a', {
            links: [{ kind: 'task', task: 'filed', run: '' }, { kind: 'run', task: 'a', run: 'r1' }, { kind: 'proposal', task: 'a', run: 'r1', place: 'runs' },
                { kind: 'proposal', task: '', run: '', place: 'specs' }],
        })])
        await closedToo(page)
        expect((await more(page, 0)).map((a) => [a.text(), a.attributes('href')])).toEqual([
            ['Task filed', '/projects/p/queue'],
            ['Run of a', '/projects/p/runs/r1'],
            ['A proposal', '/projects/p/runs/r1'],
            ['A proposal', '/projects/p/specs'],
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
    await button(page, 'New conversation')!.trigger('click')
    await flushPromises()
    socket().accept()
    socket().tell({ type: 'started' })
    await flushPromises()
    return { asked, page }
}

describe('a conversation that lives without its page', () => {
    it('asks nothing before the page goes, and another choice and another project leave it running', async () => {
        const { asked, page } = await talking([live('dialog-n'), row('dialog-a')])
        const leaving = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(leaving)
        expect(leaving.defaultPrevented).toBe(false)
        await closedToo(page)
        await page.findAll('.talk-pick')[1].trigger('click')
        expect(socket().closed).toBe(true)
        await button(page, 'New conversation')!.trigger('click')
        await flushPromises()
        socket().accept()
        await page.setProps({ project: { id: 'q', name: 'other', path: '/other' } })
        expect(socket().closed).toBe(true)
        expect(asked.map((a) => a.path)).toEqual(['/projects/p/conversations/talk', '/projects/p/conversations/talk'])
    })

    it('says of a live one whether it has a page, when it ends and what it cost, and opens or ends it', async () => {
        const asked = daemon(async () => ({ id: 't2', talk: 'dialog-a', error: '' }))
        const page = show([live('dialog-a'), live('dialog-b', { attached: true, aloneEndsAt: null, spent: null })])
        const [alone, elsewhere] = page.findAll('.talk-pick')
        expect(alone.text()).toContain('Goes on by itself until 13:00')
        expect(elsewhere.text()).toContain('Open in another tab')
        await alone.trigger('click')
        await alone.trigger('click')
        await flushPromises()
        expect(page.find('.talk-told').text()).toContain('Ends at 15:00 at the latest')
        expect(page.find('.talk-told').text()).toContain('$0.30 so far')
        expect(posted(asked)).toEqual([['/projects/p/conversations/talk', { attach: 'dialog-a' }]])
        expect(socket().url).toContain('/terminals/t2')
        const items = await more(page, 1)
        expect(items.map((i) => i.text())).toEqual(['End the conversation'])
        await items[0].trigger('click')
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
