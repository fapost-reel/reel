import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Board } from './board'
import type { PlaceEnd, SetupPlace, SetupStart } from './boardSetup'
import BoardSettings from './components/BoardSettings.vue'
import CardBoard from './components/CardBoard.vue'
import type { TeamChange } from './settings'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
}))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(router.post).mockReset()
})

const cloud = 'https://team.youtrack.cloud'
const at = '/projects/p/settings/board'
const none = { board: { found: false, problem: '', digest: '', allowed: false }, standing: false, setup: 'free', error: '' }
const saved = { address: cloud, as: 'olena', projects: ['shop'], state: 'saved', saved: '2026-12-29T09:00:00', reason: '' }
const start = (over: Partial<SetupStart> = {}): SetupStart => ({ reason: '', byHand: false, stages: ['qa'], level: 'pull_request', place: null, kept: [saved as never], ...over })
const place = (over: Partial<SetupPlace> = {}): SetupPlace => ({ state: 'asked', address: cloud, id: '', name: 'Bookshelf', short: 'BOOK', login: 'olena', ...over })
const end = (over: Partial<PlaceEnd> = {}): PlaceEnd => ({ place: null, unnamed: false, why: '', error: '', ...over })
const shelf = { id: '0-7', name: '<b>Bookshelf</b>', short: 'BOOK' }
const state = { name: 'State', columns: [{ name: 'Open', resolved: false }, { name: 'Doing', resolved: false }, { name: 'Done', resolved: true }], unfit: [] as string[] }
const read: Board = {
    found: true, problem: '', digest: 'd9', allowed: false, allowedAt: null, command: [], hosts: [], reads: [], ids: null, columns: ['Open', 'Doing', 'Done'], policy: 'forward',
    http: { address: cloud, header: 'Authorization: Bearer <your token>', who: { tool: '', request: 'GET /api/users/me', arguments: '', column: 'login' }, token: { state: 'unknown', saved: null, reason: '', as: '', others: [] } },
    moves: [{ event: 'started', stage: '', column: 'Doing' }], read: { tool: '', request: 'GET /api/issues/{issue}', arguments: '', column: 'c' }, move: { tool: '', request: 'POST /api/issues/{issue}', arguments: '{}', column: '' },
}
const shownWhole = { preview: { old: 'schema: 1\n', new: 'schema: 1\n\nboard:\n', created: false, digest: 'd1', level: 'pull_request', board: read }, section: '', error: '' }

interface Asked { path: string; query: Record<string, string>; body: Record<string, unknown> | null }

/** The card of the settings, and a Reel that answers by the path. An answer of null never comes, an Error is one Reel did not give. */
async function setup(answers: Record<string, unknown> = {}, change: TeamChange | null = null) {
    const asked: Asked[] = []
    const all: Record<string, unknown> = {
        [at]: none, '/setup': start(), '/setup/places': { places: [shelf], more: false, error: '' }, '/setup/fields': { fields: [state], error: '' },
        '/setup/numbers': { says: '' }, '/setup/preview': shownWhole, '/setup/try': { column: 'Doing', error: '' }, ...answers,
    }
    vi.stubGlobal('fetch', vi.fn((path: string, init?: RequestInit) => {
        const [bare, query] = path.split('?')
        asked.push({ path: bare.replace(at, '') || at, query: Object.fromEntries(new URLSearchParams(query)), body: init?.body ? JSON.parse(init.body as string) : null })
        const answer = all[bare === at ? at : bare.replace(at, '')]
        if (answer instanceof Error) return Promise.reject(answer)
        return answer ? Promise.resolve({ ok: true, json: async () => answer }) : new Promise(() => {})
    }))
    const view = mount(BoardSettings, { props: { address: '/projects/p', change }, attachTo: document.body })
    await flushPromises()
    const button = (name: string) => view.findAll('button').find((b) => b.text() === name)
    const press = async (name: string) => (await button(name)!.trigger('click'), await flushPromises())
    const choose = async (id: string, option: string) => {
        await view.find('#' + id).trigger('click')
        await view.findAll('[role="option"]').find((o) => o.text().startsWith(option))!.trigger('click')
        await flushPromises()
    }
    return { view, asked, all, button, press, choose, text: () => view.text().replace(/\s+/g, ' '), to: (path: string) => asked.filter((a) => a.path === path) }
}
type Page = Awaited<ReturnType<typeof setup>>

/** As far as the columns of the first project. */
async function columns(answers: Record<string, unknown> = {}) {
    const page = await setup(answers)
    await page.press('Set up a YouTrack board')
    await page.view.find('#board-address').setValue(cloud + '/ ')
    await flushPromises()
    await page.choose('board-place', '<b>Bookshelf</b> (BOOK)')
    return page
}
const listed = (view: VueWrapper) => view.findAll('.set-paths li > span').map((c) => c.text())

describe('the setup of a board', () => {
    it('is offered where the branch describes none, and asks nothing before it is opened', async () => {
        const { asked, text, press, to, button } = await setup()
        expect(text()).toContain('set it up here or commit a section board in .reel/process.yaml')
        expect(asked).toHaveLength(1)
        await press('Set up a YouTrack board')
        expect(to('/setup')).toHaveLength(1)
        await press('Leave the setup')
        expect(button('Set up a YouTrack board')).toBeTruthy()
    })

    it('is not offered by a Reel that keeps no tokens, or beside a board', async () => {
        expect((await setup({ [at]: { ...none, setup: '' } })).button('Set up a YouTrack board')).toBeUndefined()
        expect((await setup({ [at]: { ...none, board: read } })).button('Set up a YouTrack board')).toBeUndefined()
    })

    it('says that it looks, that Reel is silent, and why no section can be sent, before anything is asked of a person', async () => {
        for (const [answer, says] of [[null, 'Looking whether a board can be set up'], [new Error('gone'), 'Reel does not answer'], [start({ reason: 'The project has no hooks.' }), 'The project has no hooks.']] as const) {
            const { view, press, text } = await setup({ '/setup': answer })
            await press('Set up a YouTrack board')
            expect(text()).toContain(says)
            expect(view.find('input').exists()).toBe(false)
        }
    })

    it('takes the token for the typed address, and keeps nothing of it', async () => {
        const { view, press, text, all, to } = await setup({ '/setup': start({ kept: [] }) })
        await press('Set up a YouTrack board')
        expect(view.find('input[type="password"]').exists()).toBe(false)
        await view.find('#board-address').setValue(' ' + cloud + '/ ')
        expect(text()).toContain('Your token goes to this address and is kept in the Keychain. It needs the scope YouTrack, and YouTrack Administration to create a project.')
        expect(text()).toContain('It may do more than Reel does with it')
        const field = view.find('input[type="password"]')
        await field.setValue('typed-by-hand')
        await view.find('form').trigger('submit')
        const [path, body, options] = vi.mocked(router.post).mock.calls[0]
        expect([path, body]).toEqual([at + '/setup/token', { address: cloud, password: 'typed-by-hand' }])
        expect((field.element as HTMLInputElement).value).toBe('')
        options!.onError!({ tracker_token: 'It does not take the token (HTTP 401).' } as never)
        options!.onFinish!({} as never)
        await flushPromises()
        expect(text()).toContain('It does not take the token (HTTP 401).')
        expect(to('/setup/places')).toHaveLength(0)
        all['/setup'] = start()
        options!.onSuccess!({} as never)
        await flushPromises()
        expect(text()).toContain('A token for this address is saved, as olena.')
        expect(text()).toContain('shop')
        expect(to('/setup/places').map((a) => a.query)).toEqual([{ address: cloud, search: '' }])
        await press('Replace')
        expect(view.find('input[type="password"]').exists()).toBe(true)
        expect(text()).toContain('one token for each address, so another one serves these projects too: shop.')
    })

    it('lists the projects with the one Reel made first, and searches for those that are not there', async () => {
        const { view, press, to, text, choose, all } = await setup({
            '/setup': start({ place: place({ state: 'made', id: '0-9', name: 'Mine', short: 'MINE' }) }),
            '/setup/places': { places: [shelf, { id: '0-9', name: 'Mine', short: 'MINE' }], more: true, error: '' },
        })
        await press('Set up a YouTrack board')
        expect((view.find('#board-address').element as HTMLInputElement).value).toBe(cloud)
        await view.find('#board-place').trigger('click')
        expect(view.findAll('[role="option"]').map((o) => o.text())).toEqual(['Mine (MINE)Made by Reel', '<b>Bookshelf</b> (BOOK)'])
        await view.find('#board-place').trigger('click')
        await choose('board-place', 'Mine')
        expect(text()).toContain('Not all projects are listed')
        all['/setup/places'] = { places: [], more: false, error: '' }
        await view.find('input[type="search"]').setValue('shelf')
        await view.find('.set-value form').trigger('submit')
        await flushPromises()
        expect(to('/setup/places').at(-1)!.query).toEqual({ address: cloud, search: 'shelf' })
        // What was chosen stays chosen.
        expect(view.find('#board-place').text()).toContain('Mine (MINE)')
    })

    it('says so when there is no project, no answer or no field of a state', async () => {
        const empty = await setup({ '/setup/places': { places: [], more: false, error: '' } })
        await empty.press('Set up a YouTrack board')
        await empty.view.find('#board-address').setValue(cloud)
        await flushPromises()
        expect(empty.text()).toContain('Your token sees no project.')
        const refused = await setup({ '/setup/places': { places: [], more: false, error: 'There is no connection to it.' } })
        await refused.press('Set up a YouTrack board')
        await refused.view.find('#board-address').setValue(cloud)
        await flushPromises()
        expect(refused.text()).toContain('There is no connection to it.')
        refused.all['/setup/places'] = { places: [shelf], more: false, error: '' }
        await refused.press('Try again')
        expect(refused.view.find('#board-place').exists()).toBe(true)
        expect((await columns({ '/setup/fields': { fields: [], error: '' } })).text()).toContain('have no state')
        expect((await columns({ '/setup/fields': { fields: [], error: 'YouTrack does not show you the settings.' } })).text()).toContain('does not show you the settings')
        expect((await columns({ '/setup/numbers': { says: 'No card of BOOK would move.' } })).text()).toContain('No card of BOOK would move.')
    })

    it('makes a project by one press, after it has said what will be there for good', async () => {
        const { view, press, to, text, button } = await setup({ '/setup/create': null, '/setup/numbers': { says: 'Add this line.' } })
        await press('Set up a YouTrack board')
        await view.find('#board-address').setValue(cloud)
        await flushPromises()
        await press('Create a project')
        const make = () => button('Create the project in YouTrack')!
        expect(make().attributes('disabled')).toBeDefined()
        expect(to('/setup/numbers')).toHaveLength(0)
        await view.find('#board-new-name').setValue(' Bookshelf ')
        await view.find('#board-new-short').setValue('book')
        await flushPromises()
        expect(text()).toContain('YouTrack will have a new project Bookshelf (BOOK) at team.youtrack.cloud, led by you, and others there may see it. Reel removes nothing in YouTrack: it stays there also when you take the connection back or disconnect the project.')
        expect(text()).toContain('Add this line.')
        await make().trigger('click')
        await make().trigger('click')
        expect(to('/setup/create').map((a) => a.body)).toEqual([{ address: cloud, name: 'Bookshelf', short: 'BOOK', template: 'scrum' }])
        expect(make().attributes('disabled')).toBeDefined()
        expect(text()).toContain('goes on when you leave the page')
        expect(view.findAll('.btn.primary')).toHaveLength(1)
    })

    it('goes on with the project that was made', async () => {
        const page = await creating({ '/setup/create': end({ place: place({ state: 'made', id: '0-7' }) }) })
        expect(page.to('/setup/fields').map((a) => a.query)).toEqual([{ address: cloud, place: '0-7' }])
        expect(listed(page.view)).toEqual(['Open', 'Doing'])
        expect(page.button('Create the project in YouTrack')).toBeUndefined()
    })

    it('keeps the form with the reason when nothing was made', async () => {
        for (const answer of [end({ why: 'YouTrack does not let you create a project.' }), end({ error: 'BOOK is taken.' }), new Error('gone')]) {
            const page = await creating({ '/setup/create': answer })
            expect(page.text()).toContain(answer instanceof Error ? 'Reload the page: Reel keeps how the request ended.' : answer.why || answer.error)
            expect(page.button('Create the project in YouTrack')).toBeTruthy()
        }
    })

    it('asks the person where the end is not known, and offers no second one', async () => {
        const page = await creating({ '/setup/create': end({ place: place(), why: 'There was no answer.' }), '/setup/settle': end({ place: place(), unnamed: true, why: 'BOOK is there.' }) })
        expect(page.text()).toContain('It is not known yet whether Bookshelf (BOOK) was made at ' + cloud + '. There was no answer.')
        expect(page.button('Create a project') ?? page.button('Create the project in YouTrack')).toBeUndefined()
        // Another one can be chosen meanwhile.
        expect(page.view.find('#board-place').exists()).toBe(true)
        page.all['/setup/settle'] = end({ place: place(), error: 'There is no connection to it.' })
        await page.press('Look again')
        expect(page.text()).toContain('There is no connection to it.')
        page.all['/setup/settle'] = end({ place: place(), unnamed: true, why: 'BOOK is there.' })
        await page.press('Look again')
        expect(page.text()).toContain('BOOK is there.')
        expect(page.button('Look again') ?? page.button('It is not there')).toBeUndefined()
        page.all['/setup/settle'] = end({ why: 'BOOK is another\'s.' })
        await page.press("No, it is another's")
        expect(page.to('/setup/settle').map((a) => a.body)).toEqual(['look', 'look', 'theirs'].map((word) => ({ short: 'BOOK', word })))
        expect(page.text()).toContain("BOOK is another's.")
        expect(page.button('Create a project')).toBeTruthy()
    })

    it('keeps the question when the address is typed anew, before the answer or after it', async () => {
        let answer!: (how: PlaceEnd) => void
        const page = await creating({ '/setup/create': new Promise((resolve) => (answer = resolve)) })
        const again = async () => {
            await page.view.find('#board-address').setValue(cloud + 'm')
            await page.view.find('#board-address').setValue(cloud)
            await flushPromises()
        }
        await again()
        expect(page.text()).not.toContain('It is not known yet')
        answer(end({ place: place() }))
        await flushPromises()
        for (const _ of [1, 2]) {
            expect(page.text()).toContain('It is not known yet whether Bookshelf (BOOK) was made')
            expect(page.button('Look again')).toBeTruthy()
            expect(page.button('Create a project')).toBeUndefined()
            await again()
        }
    })

    it('opens at that question when the page is loaded again', async () => {
        const page = await setup({ [at]: { ...none, setup: 'asked' }, '/setup': start({ place: place() }), '/setup/settle': end({ why: 'It was not made.' }) })
        expect(page.text()).toContain('It is not known yet whether Bookshelf (BOOK) was made')
        await page.press('It is not there')
        expect(page.to('/setup/settle')[0].body).toEqual({ short: 'BOOK', word: 'absent' })
        expect(page.button('Create a project')).toBeTruthy()
    })

    it('takes the columns in the order a person gives them, and what leads to each', async () => {
        const { view, press, choose, text, to, button } = await columns({ '/setup/fields': { fields: [{ ...state, unfit: ['{odd}'] }], error: '' } })
        // A value that closes an issue is no column until a person says so: Reel would lead on a card the team has closed.
        expect(listed(view)).toEqual(['Open', 'Doing'])
        expect(button('Add Done')).toBeTruthy()
        expect(text()).toContain('{odd}')
        expect(button('Show what is sent')!.attributes('disabled')).toBeDefined()
        expect(view.findAll('.btn.primary')).toHaveLength(1)
        expect(view.findAll('th').map((h) => h.text()).slice(4, 9)).toEqual(['A run starts', 'The pull request is opened', 'The stage qa begins to wait', 'The stage qa is over', 'The work is merged'])
        await choose('board-event-0', 'Doing')
        await choose('board-event-4', 'Done')
        expect(listed(view)).toEqual(['Open', 'Doing', 'Done'])
        await view.find('[aria-label="Remove Doing"]').trigger('click')
        // Nothing leads to a column that was taken out.
        expect(view.find('#board-event-0').text()).toBe('No move')
        await choose('board-event-3', 'Doing')
        expect(listed(view)).toEqual(['Open', 'Done', 'Doing'])
        await choose('board-policy', 'Ask')
        await press('Show what is sent')
        expect(to('/setup/preview')[0].body).toEqual({
            address: cloud, field: 'State', columns: ['Open', 'Done', 'Doing'], policy: 'ask',
            moves: [{ event: 'ended', stage: 'qa', column: 'Doing' }, { event: 'merged', stage: '', column: 'Done' }],
        })
    })

    it('lets a person choose the field only where there are several', async () => {
        const { view, choose } = await columns({ '/setup/fields': { fields: [state, { name: 'Stage', columns: [{ name: 'Backlog', resolved: false }], unfit: [] }], error: '' } })
        expect(listed(view)).toEqual([])
        await choose('board-field', 'Stage')
        expect(listed(view)).toEqual(['Backlog'])
        expect((await columns()).view.find('#board-field').exists()).toBe(false)
    })
})

/** Presses the button that makes a project. */
async function creating(answers: Record<string, unknown>): Promise<Page> {
    const page = await setup(answers)
    await page.press('Set up a YouTrack board')
    await page.view.find('#board-address').setValue(cloud)
    await flushPromises()
    await page.press('Create a project')
    await page.view.find('#board-new-name').setValue('Bookshelf')
    await page.view.find('#board-new-short').setValue('BOOK')
    await page.press('Create the project in YouTrack')
    return page
}

/** What would be sent is on the page. */
async function previewed(answers: Record<string, unknown> = {}) {
    const page = await columns(answers)
    await page.choose('board-event-0', 'Doing')
    await page.press('Show what is sent')
    return page
}

describe('what a setup sends', () => {
    it('is shown whole before the press that sends and allows it', async () => {
        const { text, view } = await previewed()
        for (const part of ['This changes .reel/process.yaml', 'board:', 'opens a pull request and leaves it for you to merge', 'GET /api/issues/{issue}', 'POST /api/issues/{issue}',
            'The whole team sees the cards move, in your name.', 'other clones', 'from this press on moves its card once this text is on the default branch']) {
            expect(text(), part).toContain(part)
        }
        expect(document.activeElement).toBe(view.find('.set-preview').element)
    })

    it('is sent by its digest with the choices it was made of, once', async () => {
        const { press, asked } = await previewed()
        await press('Send and allow')
        const calls = vi.mocked(router.post).mock.calls
        expect(calls).toHaveLength(1)
        expect(calls[0].slice(0, 2)).toEqual([at + '/setup', {
            address: cloud, field: 'State', columns: ['Open', 'Doing'], policy: 'forward', moves: [{ event: 'started', stage: '', column: 'Doing' }], digest: 'd1',
        }])
        const before = asked.filter((a) => a.path === at).length
        calls[0][2]!.onSuccess!({} as never)
        await flushPromises()
        expect(asked.filter((a) => a.path === at)).toHaveLength(before + 1)
    })

    it('is put away when a choice changes, so that nothing is allowed unseen', async () => {
        const { choose, button } = await previewed()
        await choose('board-event-4', 'Done')
        expect(button('Send and allow')).toBeUndefined()
        expect(button('Show what is sent')).toBeTruthy()
    })

    it('is shown anew when the file has changed, and says why it was refused', async () => {
        const { press, to, text, button } = await previewed()
        await press('Send and allow')
        const answer = vi.mocked(router.post).mock.calls[0][2]!
        answer.onError!({ changed: 'The file has changed since.' } as never)
        answer.onFinish!({} as never)
        await flushPromises()
        expect(to('/setup/preview')).toHaveLength(2)
        expect(text()).toContain('The file has changed since. This is what would be sent now.')
        await press('Send and allow')
        const second = vi.mocked(router.post).mock.calls[1][2]!
        second.onError!({ board: 'The text that was sent is still under way.' } as never)
        second.onFinish!({} as never)
        await flushPromises()
        expect(text()).toContain('The text that was sent is still under way.')
        expect(button('Send and allow')).toBeTruthy()
    })

    it('is tried on an issue', async () => {
        const { view, to, text, all } = await previewed()
        const form = view.find('.set-preview form')
        expect((form.find('input').element as HTMLInputElement).value).toBe('BOOK-1')
        await form.trigger('submit')
        await flushPromises()
        expect(to('/setup/try')[0].body).toMatchObject({ issue: 'BOOK-1', field: 'State', address: cloud })
        expect(text()).toContain('BOOK-1 is in Doing')
        all['/setup/try'] = { column: '', error: 'A state machine moves the issues of this project.' }
        await form.trigger('submit')
        await flushPromises()
        expect(text()).toContain('A state machine moves the issues of this project.')
        expect(text()).not.toContain('BOOK-1 is in Doing')
    })

    it('is given to a person whose file Reel cannot add it to, and no project is made then', async () => {
        const reason = 'Reel cannot add the section board to the end of the file.'
        const { text, button } = await previewed({ '/setup': start({ reason, byHand: true }), '/setup/preview': { preview: null, section: 'board: {}', error: reason } })
        expect(text()).toContain('board: {}')
        expect(button('Send and allow') ?? button('Create a project')).toBeUndefined()
    })
})

const change = (over: Partial<TeamChange> = {}): TeamChange => ({
    state: 'waiting', underWay: true, reason: '', url: 'https://github.com/o/r/pull/7', number: 7, branch: 'task/board-1', level: 'merge', keys: [cloud, 'Open'], command: '', at: '2026-12-29T10:00:00', ...over,
})

describe('a section on its way', () => {
    const allowed = { ...none, standing: true }

    it('is said to be allowed, and no earlier text is spoken of', async () => {
        const { text, button } = await setup({ [at]: allowed }, change())
        expect(text()).toContain('Waiting to be merged')
        expect(text()).toContain('You allowed this board. Cards move once this text is on the default branch.')
        expect(text()).not.toContain('An earlier text')
        expect(text()).not.toContain('None.')
        expect(button('Set up a YouTrack board')).toBeUndefined()
        expect(button('Turn off')).toBeTruthy()
    })

    it('can be set up again once nothing is under way', async () => {
        for (const state of ['opened', 'failed'] as const) {
            const { button, text } = await setup({ [at]: allowed }, change({ state, underWay: false }))
            expect(button('Set up a YouTrack board')).toBeTruthy()
            expect(text()).not.toContain('An earlier text')
        }
        // Turned off, it is not allowed any more.
        expect((await setup({ [at]: none }, change())).text()).not.toContain('You allowed this board')
    })

    it('is over when it is merged: the branch is read again', async () => {
        const { view, to, text } = await setup({ [at]: allowed }, change())
        await view.setProps({ change: change({ state: 'merged', underWay: false }) })
        await flushPromises()
        expect(to(at)).toHaveLength(2)
        // Merged and taken out of the file since: an old change says nothing.
        expect(text()).toContain('None.')
        expect(text()).toContain('An earlier text is still allowed')
    })

    it('is what the page of reviews speaks of', async () => {
        const said = async (sent: { url: string; number: number } | null, answer: unknown = allowed) => {
            vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => answer })))
            const view = mount(CardBoard, { props: { address: '/projects/p', board: { allowed: true, error: '', columns: ['Open'], cards: [], over: 0, sent } } })
            await flushPromises()
            return view.find('.banner')
        }
        const waits = await said({ url: 'https://github.com/o/r/pull/7', number: 7 })
        expect(waits.text().replace(/\s+/g, ' ')).toBe('The board you allowed is not on the default branch yet, so no card is read. Pull request #7')
        expect(waits.find('a').attributes('href')).toBe('https://github.com/o/r/pull/7')
        expect((await said({ url: '', number: 0 })).find('a').attributes('href')).toBe('/projects/p/settings#team')
        expect((await said(null)).text()).toContain('describes no board that Reel can take')
        // The branch describes another board than the one that was sent.
        expect((await said({ url: '', number: 0 }, { ...allowed, board: { ...read, digest: 'd2' } })).text()).toContain('is not the one you allowed')
        expect((await said({ url: '', number: 0 }, { ...allowed, board: { ...none.board, problem: 'columns: write two' } })).text()).toContain('describes no board that Reel can take')
    })
})
