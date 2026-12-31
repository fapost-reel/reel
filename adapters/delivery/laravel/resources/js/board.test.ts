import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Board, BoardHTTP, Card } from './board'
import BoardSettings from './components/BoardSettings.vue'
import CardBoard from './components/CardBoard.vue'
import CardPanel from './components/CardPanel.vue'
import TrackerTokens from './components/TrackerTokens.vue'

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
    moving: '', order: '', ask: null, unread: '', unreadAt: null, unclear: false, ...over,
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

    it('does not call a board silent that answers and gives the card no place', () => {
        const at = { unread: 'the card stands in several columns', unreadAt: '2026-12-27T11:00:00', unclear: true }
        const says = 'Since 27 Dec, 11:00 Reel cannot tell from the board where the card is: the card stands in several columns'
        vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ board: null, standing: false, error: '' }) })))
        const onBoard = { ...card(at), run: 'r1', task: 'fp-12-a', idle: false }
        const all = mount(CardBoard, { props: { address: '/projects/p', board: { allowed: true, error: '', columns: ['In Review'], cards: [onBoard], over: 0, sent: null } } })
        for (const text of [said(at), all.text().replace(/\s+/g, ' ')]) {
            expect(text).toContain(says)
            expect(text).not.toContain('for a day')
        }
    })
})

const board = (over: Partial<Board> = {}): Board => ({
    found: true, problem: '', digest: 'd1', allowed: false, allowedAt: null, command: ['tracker-mcp', '--name', 'my board'],
    hosts: ['tracker.example.com'], reads: ['~/.config/tracker/board.json'], http: null, item: '', none: '', columnId: '', effect: '', ids: null, columns: ['Open', 'In Review', 'Done'], policy: 'forward',
    moves: [{ event: 'opened', stage: '', column: 'In Review' }, { event: 'waiting', stage: 'qa', column: 'Done' }, { event: 'merged', stage: '', column: 'Done' }],
    read: { tool: 'get_issue', request: '', arguments: '{\n  "issueId": "{issue}"\n}', column: 'state' },
    move: { tool: 'update_issue', request: '', arguments: '{\n  "State": "{column}"\n}', column: '' },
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

const overHTTP = (token: Partial<BoardHTTP['token']> = {}, over: Partial<Board> = {}): Board => board({
    command: [], hosts: [], reads: [], ids: { Open: 'id-1', 'In Review': 'id-2', Done: 'id-3' },
    http: {
        address: 'https://team.youtrack.cloud', page: '', from: '', header: 'Authorization: Bearer <your token>',
        who: { tool: '', request: 'GET /api/users/me?fields=login', arguments: '', column: 'login' },
        token: { state: 'missing', saved: null, reason: '', as: '', others: [], ...token },
    },
    read: { tool: '', request: 'GET /api/issues/{issue}?fields=state', arguments: '', column: 'state.name' },
    move: { tool: '', request: 'POST /api/issues/{issue}', arguments: '{\n  "state": "{column}"\n}', column: '' }, item: '', none: '', columnId: '', effect: '',
    ...over,
})
const saved = { state: 'saved', saved: '2026-12-29T09:00:00', as: 'olena' } as const

/** The page of a board over HTTP. The tracker says who, or nothing at all when it is null. */
async function tracked(it: Board, who: { as: string; error: string } | null, standing = it.allowed) {
    const asked: string[] = []
    vi.stubGlobal('fetch', vi.fn((path: string) => {
        asked.push(path)
        const json = path.endsWith('/token') ? who : { board: it, standing, error: '' }
        return json ? Promise.resolve({ ok: true, json: async () => json }) : new Promise(() => {})
    }))
    const view = mount(BoardSettings, { props: { address: '/projects/p' } })
    await flushPromises()
    return { view, asked, text: () => view.text().replace(/\s+/g, ' '), button: (name: string) => view.findAll('button').find((b) => b.text() === name) }
}

describe('a board over HTTP', () => {
    it('shows every request before the yes, and asks the tracker nothing', async () => {
        const { view, asked, text } = await tracked(overHTTP(), null)
        for (const part of ['https://team.youtrack.cloud', 'Authorization: Bearer <your token>', 'GET /api/users/me?fields=login', 'login', 'GET /api/issues/{issue}?fields=state',
            'state.name', 'POST /api/issues/{issue}', '"state": "{column}"', 'id-1', 'id-2', 'id-3', 'in your name', 'must change nothing']) {
            expect(text(), part).toContain(part)
        }
        for (const none of ['Program', 'Hosts', 'Files it reads', 'undefined', 'null']) expect(text(), none).not.toContain(none)
        expect(asked).toEqual(['/projects/p/settings/board'])
        expect(view.find('input').exists()).toBe(false)
    })

    it('says before the yes that a token is there, and whose', async () => {
        expect((await tracked(overHTTP(saved), null)).text()).toContain('A token for this address is saved, as olena. Reel uses it at once.')
        expect((await tracked(overHTTP(), null)).text()).not.toContain('is saved')
    })

    it('takes the token once the board is allowed, and keeps nothing of it', async () => {
        const { view, button, asked } = await tracked(overHTTP({}, { allowed: true, allowedAt: '2026-12-29T09:00:00' }), null)
        expect(asked).toEqual(['/projects/p/settings/board'])
        expect(view.text()).toContain('It may do more than Reel does with it')
        const field = view.find('input[type="password"]')
        await field.setValue('typed-by-hand')
        await view.find('form').trigger('submit')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/settings/board/token', { digest: 'd1', password: 'typed-by-hand' }]])
        expect((field.element as HTMLInputElement).value).toBe('')
        vi.mocked(router.post).mock.calls[0][2]!.onError!({ tracker_token: 'Not this one.' } as never)
        vi.mocked(router.post).mock.calls[0][2]!.onFinish!({} as never)
        await flushPromises()
        expect(view.text()).toContain('Not this one.')
        expect(button('Turn off')).toBeTruthy()
    })

    it('says whose the saved token is, and which projects a new one changes', async () => {
        const { text, button } = await tracked(overHTTP({ ...saved, others: ['shop', 'docs'] }, { allowed: true, allowedAt: '2026-12-29T09:00:00' }), { as: 'taras', error: '' })
        expect(text()).toContain('Saved 29 Dec 2026, as taras')
        expect(text()).toContain('shop, docs')
        expect(button('Replace')).toBeTruthy()
        const refused = await tracked(overHTTP(saved, { allowed: true, allowedAt: '2026-12-29T09:00:00' }), { as: '', error: 'It does not take the token (HTTP 401).' })
        expect(refused.text()).toContain('It does not take the token (HTTP 401).')
    })

    it('can be turned off while the tracker is silent', async () => {
        const { asked, button } = await tracked(overHTTP(saved, { allowed: true, allowedAt: '2026-12-29T09:00:00' }), null)
        expect(asked).toContain('/projects/p/settings/board/token')
        await button('Turn off')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/settings/board/off', {}])
    })

    /** One whose token gh holds. */
    const ofGh = (over: Partial<Board> = {}, token: Partial<BoardHTTP['token']> = { state: '' as never }) => {
        const it = overHTTP(token, { item: 'data.items[project.id=P].id', none: 'Open', ...over })
        return { ...it, http: { ...it.http!, address: 'https://api.github.com', page: 'https://github.com/orgs/acme/projects/3', from: 'gh', header: 'Authorization: Bearer <the token of gh>' } }
    }

    it('says of the token of gh where it goes, and takes none', async () => {
        const before = await tracked(ofGh(), null)
        expect(before.view.find('a[href="https://github.com/orgs/acme/projects/3"]').text()).toBe('https://github.com/orgs/acme/projects/3')
        for (const part of ['<the token of gh>', 'data.items[project.id=P].id', 'A card with no value there counts as Open.']) expect(before.text(), part).toContain(part)
        expect(before.text()).not.toContain('is saved')
        expect(before.button('Allow these moves')).toBeTruthy()
        expect(before.asked).toEqual(['/projects/p/settings/board'])

        const allowed = { allowed: true, allowedAt: '2026-12-29T09:00:00' }
        const { view, text, button } = await tracked(ofGh(allowed), { as: 'octocat', error: '' })
        expect(text()).toContain('From gh, as octocat')
        expect(text()).toContain('It may do more than Reel does with it: Reel sends it to api.github.com alone')
        expect(view.find('input').exists() || !!button('Replace')).toBe(false)
        const lacks = await tracked(ofGh(allowed), { as: '', error: 'gh holds no right to projects for octocat.' })
        expect(lacks.text()).toContain('gh holds no right to projects for octocat.')
        await lacks.button('Look again')!.trigger('click')
        expect(lacks.asked.filter((path) => path.endsWith('/board/token'))).toHaveLength(2)
        const next = await tracked(ofGh({}, { state: 'unknown', reason: 'The tokens of trackers stay with the stable Reel.' }), null)
        expect(next.button('Allow these moves')).toBeUndefined()
    })

    it('says before the yes by what a column is known, and what a move does besides moving the card', async () => {
        const effect = 'A card led to Closed closes its issue, and one led out of it opens the issue again.'
        const said = 'A column is known by its id at data.board.lists[issuesCount=1].id, whatever it is called there now.'
        for (const allowed of [false, true]) {
            const { text } = await tracked(overHTTP({}, { columnId: 'data.board.lists[issuesCount=1].id', effect, allowed, allowedAt: allowed ? '2026-12-31T09:00:00' : null }), { as: 'ada', error: '' })
            expect(text()).toContain(said)
            expect(text()).toContain(effect)
            expect(text()).not.toContain('The card that a move names')
        }
        expect((await tracked(overHTTP(), null)).text()).not.toContain('A column is known by its id')
    })

    it('takes no yes where this Reel keeps no tokens', async () => {
        const { text, button } = await tracked(overHTTP({ state: 'unknown', reason: 'The tokens of trackers stay with the stable Reel.' }), null)
        expect(text()).toContain('stay with the stable Reel')
        expect(button('Allow these moves')).toBeUndefined()
    })
})

describe('the tokens of trackers on This Mac', () => {
    const trackers = [
        { address: 'https://team.youtrack.cloud', as: 'olena', projects: ['app', 'shop'], state: 'saved', saved: '2026-12-29T09:00:00', reason: '' },
        { address: 'https://api.clickup.com', as: '', projects: [], state: 'unreadable', saved: null, reason: 'The Keychain could not be asked.' },
    ] as const

    it('lists each with its projects, and removes the one that is pressed', async () => {
        const view = mount(TrackerTokens, { props: { trackers: trackers.map((t) => ({ ...t, projects: [...t.projects] })) } })
        const rows = view.findAll('tr')
        expect(rows[0].text().replace(/\s+/g, ' ')).toContain('Saved 29 Dec 2026, as olena')
        expect(rows[0].text()).toContain('app, shop')
        expect(rows[1].text()).toContain('The Keychain could not be asked.')
        expect(rows[1].text()).toContain('No project uses it')
        expect(view.text()).toContain('take it back there too')
        await rows[1].find('button').trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/machine/trackers/remove', { address: 'https://api.clickup.com' }])
        vi.mocked(router.post).mock.calls[0][2]!.onError!({ tracker_token: 'It may still be there.' } as never)
        await flushPromises()
        expect(view.findAll('tr')[1].text()).toContain('It may still be there.')
        expect(view.findAll('tr')[0].text()).not.toContain('It may still be there.')
    })

    it('is not there without one', () => {
        expect(mount(TrackerTokens, { props: { trackers: [] } }).find('section').exists()).toBe(false)
    })
})
