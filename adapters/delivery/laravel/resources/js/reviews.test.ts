import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { ask } from './actions'
import Reviews from './pages/Reviews.vue'
import { reload, useLive } from './socket'
import type { BoardCard, Frame, OpenPull, Review, ReviewRequest, Reviews as Read } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], reload: vi.fn(async () => true), useLive: vi.fn(() => ref('live')) }))
vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, usePage: () => ({ url: '/' }) }))
vi.mock('./actions', () => ({ ask: vi.fn() }))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(reload).mockClear()
    vi.mocked(ask).mockReset().mockResolvedValue({ board: { found: true, problem: '', allowed: true }, error: '' })
})

const now = Date.parse('2026-12-28T12:00:00Z')
const ago = (hours: number) => new Date(now - hours * 3_600_000).toISOString()
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' }, runs: [], now: ago(0),
}
const request = (number: number, state: ReviewRequest['state'], more: Partial<ReviewRequest> = {}): ReviewRequest => ({
    url: 'https://github.com/o/r/pull/' + number, number, title: 'Change ' + number, author: 'ada', state, unread: '', since: ago(2), named: false, ...more,
})
const review: Review = {
    read: true, over: false, error: '', unread: '', unreadAt: null, rounds: 2,
    reviewers: [{ name: 'bo', kind: 'person', state: 'follow_up', rounds: [
        { verdict: 'changes_requested', reviewed: true, review: { from: ago(9), to: ago(8), why: '' }, fixes: { from: ago(8), to: ago(3), why: '' } },
        { verdict: '', reviewed: false, review: { from: ago(3), to: null, why: '' }, fixes: null },
    ] }],
}
const pull = (more: Partial<OpenPull> = {}): OpenPull => ({
    url: 'https://github.com/o/r/pull/31', run: 'r1', task: 'night-theme', opened: ago(9), review,
    waits: [{ name: 'team-review', signal: 'approved', wait: 4, span: { from: ago(9), to: ago(0), open: true, outcome: '' }, stuck: '' }], ...more,
})
const card = (issue: string, column: string, more: Partial<BoardCard> = {}): BoardCard => ({
    issue, column, byReel: false, at: null, instead: '', left: false, moving: '', order: '', ask: null, unread: '', unreadAt: null, run: 'run-' + issue, task: issue + '-a', idle: false, ...more,
})
const nothing: Read = {
    held: false, requests: { read: true, silent: [], items: [], done: 0 }, pulls: [], board: { allowed: true, error: '', columns: ['Open', 'In Review'], cards: [], over: 0 },
}
const show = (part: Partial<Read> = {}) =>
    mount(Reviews, { props: { ...frame, reviews: { ...nothing, ...part } }, global: { stubs: { AppLayout: { template: '<div><slot name="title" /><slot /></div>' } } } })
type Page = ReturnType<typeof show>
const section = (page: Page, name: string) => page.find('section[aria-label="' + name + '"]')
const asked = (page: Page) => section(page, 'Reviews asked of you')
/** The requests under each heading. */
const groups = (page: Page) => Object.fromEntries(asked(page).findAll('[data-group]').map((g) => [g.attributes('data-group'), g.findAll('li a').map((a) => a.text())]))
const requests = (items: ReviewRequest[], more: Partial<Read['requests']> = {}) => ({ requests: { ...nothing.requests, items, ...more } })

describe('the reviews asked of the person', () => {
    it('stand by whose turn it is, and lead to the forge', () => {
        const page = show(requests([request(3, 'follow_up'), request(2, 'new', { named: true }), request(4, 'author'), request(5, '', { since: null, unread: 'the pushes are not shown' }), request(9, 'done', { since: null })], { done: 24 }))
        expect(groups(page)).toEqual({ ask: ['#3 Change 3', '#2 Change 2'], author: ['#4 Change 4'], unknown: ['#5 Change 5'], done: ['#9 Change 9'] })
        const first = asked(page).find('[data-group="ask"] li')
        expect(first.find('a').attributes()).toMatchObject({ href: 'https://github.com/o/r/pull/3', target: '_blank', rel: 'noopener' })
        expect(first.text()).toContain('ada')
        expect(first.text()).toContain('follow-up')
        expect(first.text()).toContain('2h')
        expect(first.text()).not.toContain('channel')
        expect(asked(page).findAll('[data-group="ask"] li')[1].text()).toContain('from the channel')
        expect(asked(page).find('[data-group="unknown"] .nod').attributes('title')).toBe('the pushes are not shown')
        // The last ones, and how many there were.
        const done = asked(page).find('details[data-group="done"]')
        expect(done.attributes('open')).toBeUndefined()
        expect(done.find('summary').text()).toMatch(/24/)
    })

    it('have no number for a wait nobody told the time of', () => {
        const page = show(requests([request(1, 'new', { since: null })]))
        expect(asked(page).find('li .nod').text()).toBe('no data')
    })

    it('show what others wrote as text, and no address but https', () => {
        const page = show(requests([request(1, 'new', { title: '<img src=x onerror=alert(1)>', author: '<b>ada</b>', url: 'javascript:alert(1)' })]))
        expect(page.find('img').exists()).toBe(false)
        expect(asked(page).find('b').exists()).toBe(false)
        expect(asked(page).text()).toContain('<img src=x onerror=alert(1)>')
        expect(asked(page).find('li a').exists()).toBe(false)
    })

    it('say that nobody asks only where the forge was read and is read', () => {
        const none = 'Nobody waits for your review'
        expect(asked(show()).text()).toContain(none)
        const unread = asked(show({ requests: { read: false, silent: [], items: [], done: 0 } }))
        expect(unread.text()).toContain('Not read yet')
        expect(unread.text()).not.toContain(none)
        const silent = asked(show(requests([], { silent: [{ source: 'forge', why: 'the token is not taken', since: ago(5), read: true }, { source: 'channel', why: 'nobody is there', since: ago(1), read: true }] })))
        expect(silent.text()).not.toContain(none)
        expect(silent.findAll('.banner').map((b) => b.text())).toEqual([
            expect.stringMatching(/^GitHub has not been read since 28 Dec, .*: the token is not taken$/), expect.stringMatching(/^The team's channel has not been read since .*: nobody is there$/),
        ])
        const never = asked(show(requests([], { read: false, silent: [{ source: 'forge', why: 'nobody is signed in', since: ago(5), read: false }] })))
        expect(never.find('.banner').text()).toBe('GitHub has not been read yet: nobody is signed in')
        // Somebody may have asked in the channel alone.
        const channel = asked(show(requests([], { silent: [{ source: 'channel', why: 'nobody is there', since: ago(1), read: false }] })))
        expect(channel.find('.banner').text()).toBe("The team's channel has not been read yet: nobody is there")
        expect(channel.text()).not.toContain(none)
    })
})

describe('the open pull requests', () => {
    const own = (page: Page) => section(page, 'Your pull requests')

    it('stand with their task, whose turn it is, the stage that waits and the rounds', () => {
        const page = own(show({ pulls: [pull()] }))
        expect(page.find('a[href="/projects/p/runs/r1"]').text()).toBe('night-theme')
        expect(page.find('a[target="_blank"]').attributes('href')).toBe('https://github.com/o/r/pull/31')
        expect(page.find('a[target="_blank"]').text()).toBe('#31 on GitHub')
        expect(page.text()).toContain('2 rounds · bo to review, 3h 00m')
        expect(page.text()).toContain('team-review')
        expect(page.text()).toContain('9h 00m')
        expect(page.findAll('tbody tr')).toHaveLength(2)
    })

    it('say in words what is not there', () => {
        expect(own(show()).text()).toContain('No pull request of a run is open')
        const page = own(show({ pulls: [pull({ url: 'http://x/1', review: { ...review, read: false, rounds: 0, reviewers: [] }, waits: [] })] }))
        expect(page.text()).toContain('Not read yet')
        expect(page.find('a[target="_blank"]').exists()).toBe(false)
    })
})

describe('the cards', () => {
    const board = (page: Page) => section(page, 'Your cards')
    const columns = (page: Page) => board(page).findAll('.board-column').map((c) => [c.find('h3').text(), ...c.findAll('li').map((l) => l.find('b').text())])
    const cards = (list: BoardCard[], more: Partial<Read['board']> = {}) => ({ board: { ...nothing.board, cards: list, ...more } })

    it('stand in the columns of the board, and none is lost', () => {
        const page = show(cards([card('FP-1', 'In Review'), card('FP-2', 'Open', { byReel: true, at: ago(4) }), card('FP-3', '<b>Odd</b>'), card('FP-4', ''), card('FP-5', '', { idle: true })], { over: 3 }))
        expect(columns(page)).toEqual([['Open 1', 'FP-2'], ['In Review 1', 'FP-1'], ['<b>Odd</b> 1', 'FP-3'], ['Not read yet 1', 'FP-4'], ['Not followed yet 1', 'FP-5']])
        expect(board(page).text()).toContain('moved by Reel')
        expect(board(page).text()).toContain('3 cards that are finished are not shown')
        expect(board(page).find('a[href="/projects/p/runs/run-FP-2"]').text()).toBe('FP-2-a')
    })

    it('that ask lead to where they are answered', () => {
        const page = board(show(cards([card('FP-1', 'Open', { ask: { seq: 7, why: 'back', column: 'Open', to: 'In Review' } }), card('FP-2', 'Open', { unread: 'no such program', unreadAt: ago(30) })])))
        const [asks, silent] = page.findAll('.board-card')
        expect(asks.text()).toContain('Somebody took the card back to Open.')
        expect(asks.find('.tone-wait').exists()).toBe(true)
        expect(asks.findAll('a').at(-1)!.attributes('href')).toBe('/projects/p/runs/run-FP-1')
        expect(page.findAll('button').every((b) => b.attributes('aria-label')?.startsWith('Copy the id'))).toBe(true)
        expect(silent.text()).toContain('no such program')
    })

    it('are said to be read no more once the board is another than the one the person allowed', async () => {
        const text = 'is not the one you allowed'
        const said = async (answer: unknown, part: Partial<Read> = cards([card('FP-1', 'Open')])) => {
            vi.mocked(ask).mockReset().mockResolvedValue(answer)
            const page = show(part)
            await flushPromises()
            return board(page)
        }
        const other = await said({ board: { found: true, problem: '', allowed: false }, error: '' })
        expect(other.text()).toContain(text)
        expect(other.find('.banner a').attributes('href')).toBe('/projects/p/settings')
        expect(ask).toHaveBeenCalledWith('/projects/p/settings/board')
        expect((await said({ board: { found: true, problem: '', allowed: true }, error: '' })).text()).not.toContain(text)
        // There is nothing to allow in a branch that describes no board, or one that cannot be taken.
        for (const gone of [{ found: false, problem: '', allowed: false }, { found: true, problem: 'columns: write two', allowed: false }]) {
            const none = await said({ board: gone, error: '' })
            expect(none.find('.banner').text()).toBe('The default branch describes no board that Reel can take, so no card is read. Settings says more.')
            expect(none.find('.banner a').attributes('href')).toBe('/projects/p/settings')
        }
        // A branch that cannot be read says nothing of its text.
        expect((await said({ board: null, error: 'no network' })).text()).not.toContain(text)
        await said({ board: { found: true, problem: '', allowed: false }, error: '' }, cards([], { allowed: false }))
        expect(ask).not.toHaveBeenCalled()
        vi.mocked(ask).mockReset().mockRejectedValue(new Error('Reel answered 500.'))
        const failed = show(cards([card('FP-1', 'Open')]))
        await flushPromises()
        expect(board(failed).text()).not.toContain(text)
    })

    it('say in words why there are none', () => {
        const none = board(show(cards([], { allowed: false, columns: [] })))
        expect(none.text()).toContain('Reel follows no board')
        expect(none.find('a').attributes('href')).toBe('/projects/p/settings')
        expect(board(show(cards([], { error: 'The folder /app is not there.', columns: [] }))).text()).toContain('The folder /app is not there.')
        expect(board(show()).text()).toContain('No run carries an issue of the board')
        const over = board(show(cards([], { over: 1 })))
        expect(over.text()).toContain('1 card that is finished is not shown')
        expect(over.text()).not.toContain('No run carries')
    })
})

describe('the page', () => {
    it('says that nothing is read while git is held', () => {
        expect(show().find('.reviews > .banner').exists()).toBe(false)
        const banner = show({ held: true }).find('.reviews > .banner')
        expect(banner.text()).toContain('nothing here is read')
        // What was read before says nothing of now.
        expect(show({ held: true }).text()).not.toContain('Nobody waits for your review')
        expect(banner.find('a').attributes('href')).toBe('/projects/p/settings')
    })

    it('hears of every project, since a request may stand under another folder, and gathers what it hears', () => {
        show()
        const [asks] = vi.mocked(useLive).mock.calls.at(-1)!
        expect(asks.project).toBe('')
        expect(asks.pause).toBe(1000)
        expect(asks.request('frame')).toEqual({ only: ['runs', 'reviews'] })
        // The task folders write no event.
        window.dispatchEvent(new Event('focus'))
        expect(reload).toHaveBeenCalledWith(['reviews'])
    })
})
