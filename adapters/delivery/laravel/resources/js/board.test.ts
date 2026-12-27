import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Board, Card } from './board'
import BoardSettings from './components/BoardSettings.vue'
import CardPanel from './components/CardPanel.vue'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
}))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.mocked(router.post).mockReset()
})

const card = (over: Partial<Card> = {}): Card => ({
    issue: 'FP-12', column: 'In Review', byReel: true, at: '2026-12-27T10:00:00', instead: '', left: false,
    moving: '', order: '', ask: null, unread: '', unreadAt: null, ...over,
})
const panel = (over: Partial<Card> = {}) => mount(CardPanel, { props: { card: card(over), busy: false } })
const said = (over: Partial<Card> = {}) => panel(over).text().replace(/\s+/g, ' ')

describe('the card of a run', () => {
    it('says where it is, who put it there and when', () => {
        expect(said()).toContain('FP-12 is in In Review, moved by Reel')
        expect(said()).toContain('27 Dec, 10:00')
        expect(said({ byReel: false })).not.toContain('moved by Reel')
        expect(said({ column: '', at: null, byReel: false })).toContain('Not read yet')
        expect(panel().findAll('button')).toHaveLength(0)
    })

    it('says where Reel expected it, and why it was let be', () => {
        expect(said({ instead: 'Open' })).toContain('An event led back to Open. The policy of the project leaves the card where it is.')
        expect(said({ instead: 'Open', byReel: false })).toContain('Reel expected it in Open. Somebody else put it further, so it is left there.')
        expect(said({ instead: 'Done', byReel: false, left: true })).toContain('Reel expected it in Done. You said to leave it.')
    })

    it('asks with the reason, and the answer names the question', async () => {
        const view = panel({ ask: { seq: 41, why: 'back', column: 'Open', to: 'In Review' } })
        expect(view.text()).toContain('Somebody took the card back to Open.')
        const [move, leave] = view.findAll('button')
        expect([move.text(), leave.text()]).toEqual(['Move to In Review', 'Leave it in Open'])
        await move.trigger('click')
        await leave.trigger('click')
        expect(view.emitted('answer')).toEqual([[{ ask: 41, leave: false }], [{ ask: 41, leave: true }]])
    })

    it('has words for every reason to ask', () => {
        for (const why of ['failed', 'lost', 'unknown', 'back', 'behind', 'gone']) {
            const text = said({ column: 'Open', ask: { seq: 1, why, column: 'Open', to: 'Done' } })
            expect(text, why).not.toContain('undefined')
            expect(text, why).not.toContain('The card is in Open.')
            expect(text, why).toMatch(/\. ?Move to Done/)
        }
    })

    it('does not call a card a person left where Reel put it left by the policy', () => {
        const text = said({ instead: 'Open', byReel: true, left: true })
        expect(text).toContain('You said to leave it.')
        expect(text).not.toContain('policy')
    })

    it('shows the name of a column as text', () => {
        const view = panel({ column: '<img src=x>', byReel: false })
        expect(view.find('img').exists()).toBe(false)
        expect(view.text()).toContain('<img src=x>')
    })

    it('says that a word given waits for the board, and that the board is silent', () => {
        expect(said({ order: 'In Review', column: 'Open' })).toContain('Reel moves it to In Review once the board answers')
        expect(said({ moving: 'In Review', column: 'Open' })).toContain('A move to In Review is under way')
        const silent = said({ unread: 'the program is not found', unreadAt: '2026-12-27T11:00:00' })
        expect(silent).toContain('By 27 Dec, 11:00 the board had not been read for a day: the program is not found')
        expect(silent).toContain('FP-12 was in In Review')
    })
})

const board = (over: Partial<Board> = {}): Board => ({
    found: true, problem: '', digest: 'd1', allowed: false, allowedAt: null, command: ['tracker-mcp', '--name', 'my board'],
    hosts: ['tracker.example.com'], reads: ['~/.config/tracker/board.json'], columns: ['Open', 'In Review', 'Done'], policy: 'forward',
    moves: [{ event: 'opened', stage: '', column: 'In Review' }, { event: 'waiting', stage: 'qa', column: 'Done' }, { event: 'merged', stage: '', column: 'Done' }],
    read: { tool: 'get_issue', arguments: '{\n  "issueId": "{issue}"\n}', column: 'state' },
    move: { tool: 'update_issue', arguments: '{\n  "State": "{column}"\n}', column: '' },
    ...over,
})

async function shown(it: Board | null, standing = !!it?.allowed, error = '') {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ board: it, standing, error }) })))
    const view = mount(BoardSettings, { props: { address: '/projects/p' } })
    await flushPromises()
    return view
}

describe('the settings of the board', () => {
    it('shows all the yes covers, and the yes names it', async () => {
        const view = await shown(board())
        for (const text of ['tracker-mcp --name "my board"', 'tracker.example.com', '~/.config/tracker/board.json', 'Open, In Review, Done', 'state',
            'get_issue', '"issueId": "{issue}"', 'update_issue', '"State": "{column}"', 'The stage qa begins to wait', 'The whole team sees', 'other clones']) {
            expect(view.text(), text).toContain(text)
        }
        await view.findAll('button').find((b) => b.text() === 'Allow these moves')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/settings/board/allow', { digest: 'd1' }])
    })

    it('says what each policy does', async () => {
        const texts = new Set<string>()
        for (const policy of ['forward', 'ask', 'free']) texts.add((await shown(board({ policy }))).find('[data-policy]').text())
        expect(texts.size).toBe(3)
        expect([...texts].join()).not.toContain('undefined')
    })

    it('says since when it is allowed, and offers to turn it off', async () => {
        const view = await shown(board({ allowed: true, allowedAt: '2026-12-24T21:40:00' }))
        expect(view.text()).toContain('Allowed on 24 December, 21:40')
        expect(view.text()).not.toContain('counts by this text too')
        expect(view.text()).not.toContain('Allow these moves')
        await view.findAll('button').find((b) => b.text() === 'Turn off')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/settings/board/off', {}])
    })

    it('says that a new text takes over what happened since the first yes', async () => {
        expect((await shown(board(), true)).text()).toContain('What happened since your first yes and has moved no card yet counts by this text too.')
        expect((await shown(board())).text()).not.toContain('first yes')
    })

    it('says what to commit where there is none, and what is wrong with one', async () => {
        const none = await shown(board({ found: false, digest: '' }))
        expect(none.text()).toContain('None.')
        expect(none.text()).toContain('.reel/process.yaml')
        expect(none.findAll('button')).toHaveLength(0)
        const wrong = await shown(board({ problem: 'policy: write forward, ask or free' }), true)
        expect(wrong.find('[role="alert"]').text()).toContain('write forward')
        expect(wrong.findAll('button').map((b) => b.text())).toEqual(['Turn off'])
        expect((await shown(null, false, 'This Reel moves no cards.')).text()).toContain('This Reel moves no cards.')
    })
})
