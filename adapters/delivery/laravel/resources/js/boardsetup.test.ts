import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Board } from './board'
import type { PlaceEnd, SetupPlace, SetupStart, TrackerWords } from './boardSetup'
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
const youtrack: TrackerWords = {
    kind: 'youtrack', title: 'YouTrack', name: 'YouTrack', address: '', example: 'https://team.youtrack.cloud', program: '',
    rights: 'It needs the scope YouTrack, and YouTrack Administration to create a project.', short: 'BOOK', shortForm: '^[A-Z][A-Z0-9]{0,19}$', shortSays: 'Capital letters.',
    templates: [{ value: 'scrum', name: 'Scrum' }, { value: 'kanban', name: 'Kanban' }, { value: '', name: 'None' }], templated: 'YouTrack makes the columns by it.',
    where: 'at {host}, led by you', issues: '', fieldless: 'the issues of this project have no state',
    noun: 'project', none: 'Your token sees no project.', site: '', columns: 'The values of {field} in the order your cards go through them, at first without those that close an issue.', effect: '',
}
const start = (over: Partial<SetupStart> = {}): SetupStart => ({ reason: '', byHand: false, stages: ['qa'], level: 'pull_request', place: null, kept: [saved as never], trackers: [youtrack], ...over })
const place = (over: Partial<SetupPlace> = {}): SetupPlace => ({
    state: 'asked', kind: 'youtrack', named: 'BOOK', page: '', owner: '', address: cloud, id: '', name: 'Bookshelf', short: 'BOOK', login: 'olena', ...over,
})
const end = (over: Partial<PlaceEnd> = {}): PlaceEnd => ({ place: null, unnamed: false, why: '', error: '', ...over })
const shelf = { id: '0-7', name: '<b>Bookshelf</b>', short: 'BOOK', page: '' }
const state = { id: '', name: 'State', columns: [{ id: '', name: 'Open', resolved: false }, { id: '', name: 'Doing', resolved: false }, { id: '', name: 'Done', resolved: true }], unfit: [] as string[] }
const read: Board = {
    found: true, problem: '', digest: 'd9', allowed: false, allowedAt: null, command: [], hosts: [], reads: [], ids: null, columns: ['Open', 'Doing', 'Done'], policy: 'forward',
    http: { address: cloud, page: '', from: '', header: 'Authorization: Bearer <your token>', who: { tool: '', request: 'GET /api/users/me', arguments: '', column: 'login' }, token: { state: 'unknown', saved: null, reason: '', as: '', others: [] } },
    moves: [{ event: 'started', stage: '', column: 'Doing' }], read: { tool: '', request: 'GET /api/issues/{issue}', arguments: '', column: 'c' }, move: { tool: '', request: 'POST /api/issues/{issue}', arguments: '{}', column: '' }, item: '', none: '', columnId: '', effect: '',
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
    await page.press('Set up a board')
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
        await press('Set up a board')
        expect(to('/setup')).toHaveLength(1)
        await press('Leave the setup')
        expect(button('Set up a board')).toBeTruthy()
    })

    it('is not offered by a Reel that keeps no tokens, or beside a board', async () => {
        expect((await setup({ [at]: { ...none, setup: '' } })).button('Set up a board')).toBeUndefined()
        expect((await setup({ [at]: { ...none, board: read } })).button('Set up a board')).toBeUndefined()
    })

    it('says that it looks, that Reel is silent, and why no section can be sent, before anything is asked of a person', async () => {
        for (const [answer, says] of [[null, 'Looking whether a board can be set up'], [new Error('gone'), 'Reel does not answer'], [start({ reason: 'The project has no hooks.' }), 'The project has no hooks.']] as const) {
            const { view, press, text } = await setup({ '/setup': answer })
            await press('Set up a board')
            expect(text()).toContain(says)
            expect(view.find('input').exists()).toBe(false)
        }
    })

    it('takes the token for the typed address, and keeps nothing of it', async () => {
        const { view, press, text, all, to } = await setup({ '/setup': start({ kept: [] }) })
        await press('Set up a board')
        expect(view.find('input[type="password"]').exists()).toBe(false)
        await view.find('#board-address').setValue(' ' + cloud + '/ ')
        expect(text()).toContain('Your token goes to this address and is kept in the Keychain. It needs the scope YouTrack, and YouTrack Administration to create a project.')
        expect(text()).toContain('It may do more than Reel does with it')
        const field = view.find('input[type="password"]')
        await field.setValue('typed-by-hand')
        await view.find('form').trigger('submit')
        const [path, body, options] = vi.mocked(router.post).mock.calls[0]
        expect([path, body]).toEqual([at + '/setup/token?kind=youtrack', { address: cloud, password: 'typed-by-hand' }])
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
        expect(to('/setup/places').map((a) => a.query)).toEqual([{ address: cloud, search: '', kind: 'youtrack' }])
        await press('Replace')
        expect(view.find('input[type="password"]').exists()).toBe(true)
        expect(text()).toContain('one token for each address, so another one serves these projects too: shop.')
    })

    it('lists the projects with the one Reel made first, and searches for those that are not there', async () => {
        const { view, press, to, text, choose, all } = await setup({
            '/setup': start({ place: place({ state: 'made', id: '0-9', name: 'Mine', short: 'MINE', named: 'MINE' }) }),
            '/setup/places': { places: [shelf, { id: '0-9', name: 'Mine', short: 'MINE', page: '' }], more: true, error: '' },
        })
        await press('Set up a board')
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
        expect(to('/setup/places').at(-1)!.query).toEqual({ address: cloud, search: 'shelf', kind: 'youtrack' })
        // What was chosen stays chosen.
        expect(view.find('#board-place').text()).toContain('Mine (MINE)')
    })

    it('says so when there is no project, no answer or no field of a state', async () => {
        const empty = await setup({ '/setup/places': { places: [], more: false, error: '' } })
        await empty.press('Set up a board')
        await empty.view.find('#board-address').setValue(cloud)
        await flushPromises()
        expect(empty.text()).toContain('Your token sees no project.')
        const refused = await setup({ '/setup/places': { places: [], more: false, error: 'There is no connection to it.' } })
        await refused.press('Set up a board')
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
        await press('Set up a board')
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
        expect(page.to('/setup/fields').map((a) => a.query)).toEqual([{ address: cloud, place: '0-7', kind: 'youtrack' }])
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
        expect(page.to('/setup/settle').map((a) => a.body)).toEqual(['look', 'look', 'theirs'].map((word) => ({ named: 'BOOK', word })))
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
        expect(page.to('/setup/settle')[0].body).toEqual({ named: 'BOOK', word: 'absent' })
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
            address: cloud, place: '0-7', page: '', field: 'State', columns: ['Open', 'Done', 'Doing'], ids: {}, policy: 'ask',
            moves: [{ event: 'ended', stage: 'qa', column: 'Doing' }, { event: 'merged', stage: '', column: 'Done' }],
        })
    })

    it('lets a person choose the field only where there are several', async () => {
        const { view, choose } = await columns({ '/setup/fields': { fields: [state, { id: '', name: 'Stage', columns: [{ id: '', name: 'Backlog', resolved: false }], unfit: [] }], error: '' } })
        expect(listed(view)).toEqual([])
        await choose('board-field', 'Stage')
        expect(listed(view)).toEqual(['Backlog'])
        expect((await columns()).view.find('#board-field').exists()).toBe(false)
    })
})

/** Presses the button that makes a project. */
async function creating(answers: Record<string, unknown>): Promise<Page> {
    const page = await setup(answers)
    await page.press('Set up a board')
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
        expect(calls[0].slice(0, 2)).toEqual([at + '/setup?kind=youtrack', {
            address: cloud, place: '0-7', page: '', field: 'State', columns: ['Open', 'Doing'], ids: {}, policy: 'forward', moves: [{ event: 'started', stage: '', column: 'Doing' }], digest: 'd1',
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
        expect(button('Set up a board')).toBeUndefined()
        expect(button('Turn off')).toBeTruthy()
    })

    it('can be set up again once nothing is under way', async () => {
        for (const state of ['opened', 'failed'] as const) {
            const { button, text } = await setup({ [at]: allowed }, change({ state, underWay: false }))
            expect(button('Set up a board')).toBeTruthy()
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

const api = 'https://api.github.com'
const github: TrackerWords = {
    kind: 'github', title: 'GitHub Projects', name: 'GitHub', address: api, example: '', program: 'gh', rights: '', short: '', shortForm: '', shortSays: '', templates: [], templated: '',
    where: 'of acme, linked to acme/shop', issues: "turn on Auto-add in the project's workflows, or add them yourself",
    fieldless: 'the project has no field with a single choice',
    noun: 'project', none: 'There is no open project that this account may change.', site: '', columns: 'The values of {field} in the order your cards go through them. GitHub does not say which of these end an issue.', effect: '',
}
const both = [youtrack, github]
const page3 = 'https://github.com/orgs/acme/projects/3'
const shop = { id: 'PVT_3', name: '<i>Shop</i>', short: '', page: page3 }
const status = { id: 'PVTSSF_1', name: 'Status', columns: [{ id: 'f75a', name: 'Todo', resolved: false }, { id: '4711', name: 'Done', resolved: false }], unfit: [] as string[] }
const onHub = (over: Record<string, unknown> = {}) => ({
    '/setup': start({ trackers: both, kept: [] }), '/setup/account': { as: 'octocat', error: '' }, '/setup/places': { places: [shop], more: false, error: '' }, '/setup/fields': { fields: [status], error: '' }, ...over,
})
async function hub(over: Record<string, unknown> = {}) {
    const page = await setup(onHub(over))
    await page.press('Set up a board')
    await page.choose('board-tracker', 'GitHub Projects')
    return page
}

describe('a board of GitHub', () => {
    it('is one of the trackers to choose from, and there is no such row where only one is', async () => {
        const page = await setup(onHub())
        await page.press('Set up a board')
        expect(page.view.findAll('th').map((h) => h.text())).toEqual(['Tracker'])
        expect(page.to('/setup/account')).toHaveLength(0)
        await page.view.find('#board-tracker').trigger('click')
        expect(page.view.findAll('[role="option"]').map((o) => o.text())).toEqual(['YouTrack', 'GitHub Projects'])
        const one = await setup()
        await one.press('Set up a board')
        expect(one.view.findAll('th').map((h) => h.text())).toEqual(['Your YouTrack'])
    })

    it('has the token of gh, and no field to type an address or a token in', async () => {
        const { view, text, to } = await hub()
        expect(to('/setup/account').map((a) => a.query)).toEqual([{ kind: 'github' }])
        expect(text()).toContain('octocat, from gh')
        expect(text()).toContain('This token is not kept by Reel. It may do more than Reel does with it: Reel sends it to api.github.com alone, with the requests shown below.')
        expect(view.find('input[type="password"]').exists() || view.find('#board-address').exists()).toBe(false)
        expect(to('/setup/places').map((a) => a.query)).toEqual([{ address: api, search: '', kind: 'github' }])
    })

    it('says which right is missing before anything else is asked, and looks again', async () => {
        const said = 'gh holds no right to projects for octocat. Run `gh auth refresh --hostname github.com --scopes project`, then look again.'
        const { text, to, all, press, view } = await hub({ '/setup/account': { as: '', error: said } })
        expect(text()).toContain(said)
        expect(to('/setup/places')).toHaveLength(0)
        expect(view.find('#board-place').exists()).toBe(false)
        all['/setup/account'] = { as: 'octocat', error: '' }
        await press('Look again')
        expect(text()).not.toContain(said)
        expect(to('/setup/places')).toHaveLength(1)
        const silent = await hub({ '/setup/account': new Error('gone') })
        expect(silent.text()).toContain('Reel does not answer')
        expect(silent.button('Look again')).toBeTruthy()
        expect((await hub({ '/setup/account': null })).text()).toContain('Asking gh and GitHub')
    })

    it('has columns by their ids, and says what GitHub does not tell of them', async () => {
        const { view, choose, press, text, to } = await hub()
        await choose('board-place', '<i>Shop</i>')
        expect(text()).not.toContain('()')
        expect(to('/setup/numbers').map((a) => a.query)).toEqual([{ short: '', kind: 'github' }])
        expect(text()).toContain("Reel adds no issues to it: turn on Auto-add in the project's workflows, or add them yourself.")
        expect(listed(view)).toEqual(['Todo', 'Done'])
        expect(text()).toContain('GitHub does not say which of these end an issue. Take out what is no step of the way.')
        expect(text()).toContain('The values of Status in the order')
        expect(text()).not.toContain('PVTSSF_1')
        await choose('board-event-4', 'Done')
        await press('Show what is sent')
        expect(to('/setup/preview')[0]).toMatchObject({ query: { kind: 'github' }, body: {
            address: api, place: 'PVT_3', page: page3, field: 'PVTSSF_1', columns: ['Todo', 'Done'], ids: { Todo: 'f75a', Done: '4711' }, policy: 'forward', moves: [{ event: 'merged', stage: '', column: 'Done' }],
        } })
        expect((view.find('.set-preview form input').element as HTMLInputElement).value).toBe('1')
        await press('Send and allow')
        expect(vi.mocked(router.post).mock.calls[0][0]).toBe(at + '/setup?kind=github')
    })

    it('says so where a project has no fit field', async () => {
        const { choose, text } = await hub({ '/setup/fields': { fields: [], error: '' } })
        await choose('board-place', '<i>Shop</i>')
        expect(text()).toContain('None: the project has no field with a single choice, so Reel cannot move them.')
    })

    it('makes a project by its name alone, after it has said whose it will be', async () => {
        const { view, press, text, to, button } = await hub({ '/setup/create': end({ place: place({ kind: 'github', state: 'made', id: 'PVT_9', name: 'Shop', short: '', named: 'Shop', page: page3, address: api, owner: 'acme' }) }), '/setup/numbers': { says: 'Add this line.' } })
        await press('Create a project')
        expect(view.find('#board-new-short').exists() || view.find('#board-new-template').exists()).toBe(false)
        expect(button('Create the project in GitHub')!.attributes('disabled')).toBeDefined()
        await view.find('#board-new-name').setValue(' Shop ')
        expect(text()).toContain("GitHub will have a new project Shop of acme, linked to acme/shop, and others there may see it. Reel removes nothing in GitHub. It adds no issues either: turn on Auto-add in the project's workflows, or add them yourself.")
        expect(text()).toContain('Add this line.')
        await press('Create the project in GitHub')
        expect(to('/setup/create').map((a) => a.body)).toEqual([{ address: api, name: 'Shop', short: '', template: '' }])
        expect(to('/setup/fields').map((a) => a.query)).toEqual([{ address: api, place: 'PVT_9', kind: 'github' }])
    })

    it('asks about a project by its name, also once the repository has moved to another forge', async () => {
        const asked = place({ kind: 'github', name: 'Shop', short: '', named: 'Shop', address: api, owner: 'acme' })
        for (const trackers of [both, [youtrack]]) {
            const { text, press, to, view } = await setup(onHub({ [at]: { ...none, setup: 'asked' }, '/setup': start({ trackers, kept: [], place: asked }), '/setup/settle': end({ why: 'It was not made.' }) }))
            expect(text()).toContain('It is not known yet whether Shop was made at ' + api + ' for acme.')
            expect(text()).not.toContain('()')
            expect(view.find('#board-place').exists()).toBe(trackers === both)
            await press('It is not there')
            expect(to('/setup/settle')[0].body).toEqual({ named: 'Shop', word: 'absent' })
        }
    })

    it('begins anew when another tracker is chosen', async () => {
        const { view, choose, text, button, to } = await hub()
        await choose('board-place', '<i>Shop</i>')
        await choose('board-event-4', 'Done')
        await choose('board-tracker', 'YouTrack')
        expect(text()).not.toContain('octocat')
        expect(view.find('#board-policy').exists() || !!button('Show what is sent')).toBe(false)
        expect((view.find('#board-address').element as HTMLInputElement).value).toBe('')
        expect(text()).not.toContain('Auto-add')
        await choose('board-tracker', 'GitHub Projects')
        expect(view.find('#board-place').text()).toContain('Choose a project')
        expect(view.find('#board-policy').exists()).toBe(false)
        expect(to('/setup/account')).toHaveLength(2)
    })

    it('leaves the address of another tracker for the person to type', async () => {
        for (const state of ['asked', 'made'] as const) {
            const github = place({ state, kind: 'github', named: 'Shop', name: 'Shop', short: '', address: api, page: page3, owner: 'acme' })
            const { view, press, choose, text } = await setup(onHub({ '/setup': start({ trackers: both, kept: [], place: github }) }))
            await press('Set up a board')
            expect(text()).toContain('octocat')
            await choose('board-tracker', 'YouTrack')
            expect((view.find('#board-address').element as HTMLInputElement).value).toBe('')
            expect(view.find('input[type="password"]').exists()).toBe(false)
        }
    })
})

const lab = 'https://gitlab.example.com'
const gitlab: TrackerWords = {
    ...github, kind: 'gitlab', title: 'GitLab boards', name: 'GitLab', address: lab, program: 'glab', where: '', issues: '', fieldless: 'the board has no lists', noun: 'board', none: 'The project has no board yet.',
    site: lab + '/acme/web/shop/-/boards', columns: 'The lists of the board, in its order.', effect: 'A card led to Closed closes its issue, and one led out of it opens the issue again.',
}
const development = { id: '12', name: '<b>Development</b>', short: '', page: lab + '/acme/web/shop/-/boards/12' }
const lists = (...names: string[]) => ({ fields: [{ id: 'lists', name: 'lists', columns: names.map((name, i) => ({ id: String(41 + i), name, resolved: false })), unfit: [] }], error: '' })
async function onLab(over: Record<string, unknown> = {}) {
    const page = await setup({
        '/setup': start({ trackers: [youtrack, gitlab], kept: [] }), '/setup/account': { as: 'ada', error: '' }, '/setup/places': { places: [development], more: false, error: '' },
        '/setup/fields': lists('Open', 'Doing', 'Closed'), ...over,
    })
    await page.press('Set up a board')
    await page.choose('board-tracker', 'GitLab boards')
    return page
}

describe('a board of GitLab', () => {
    it('is chosen among those of the project, and Reel offers to make none', async () => {
        const { view, text, button, choose } = await onLab()
        expect(text()).toContain('ada, from glab')
        expect(text()).toContain('Reel sends it to gitlab.example.com alone')
        expect(view.findAll('th').map((h) => h.text())).toContain('Board in GitLab')
        expect(view.find('#board-place').text()).toContain('Choose a board')
        expect(view.findAll('button').filter((b) => b.text().startsWith('Create'))).toHaveLength(0)
        expect(view.find('a[href="' + lab + '/acme/web/shop/-/boards"]').text()).toBe('Open the boards in GitLab')
        await choose('board-place', '<b>Development</b>')
        expect(view.html()).not.toMatch(/[Pp]roject in|a project|the projects/)
        expect(button('Read again')).toBeTruthy()
    })

    it('has its lists for columns, Closed among them, and says what a move to it does', async () => {
        const { view, choose, press, text, to } = await onLab()
        await choose('board-place', '<b>Development</b>')
        expect(listed(view)).toEqual(['Open', 'Doing', 'Closed'])
        expect(text()).toContain('The lists of the board, in its order. A card led to Closed closes its issue, and one led out of it opens the issue again. Take out what is no step of the way.')
        await choose('board-event-4', 'Closed')
        await press('Show what is sent')
        expect(to('/setup/preview')[0]).toMatchObject({ query: { kind: 'gitlab' }, body: { place: '12', field: 'lists', columns: ['Open', 'Doing', 'Closed'], ids: { Open: '41', Doing: '42', Closed: '43' } } })
    })

    it('is read again once a person has made it, or a list of it, in GitLab', async () => {
        const { view, choose, press, text, all, to, button } = await onLab({ '/setup/places': { places: [], more: false, error: '' } })
        expect(text()).toContain('The project has no board yet.')
        all['/setup/places'] = { places: [development], more: false, error: '' }
        await press('Read again')
        expect(text()).not.toContain('The project has no board yet.')
        expect(to('/setup/fields')).toHaveLength(0)
        await choose('board-place', '<b>Development</b>')
        all['/setup/fields'] = lists('Open', 'Doing', 'Review', 'Closed')
        await press('Read again')
        // The new list is offered and not taken by itself.
        expect(listed(view)).toEqual(['Open', 'Doing', 'Closed'])
        expect(button('Add Review')).toBeTruthy()
        expect(to('/setup/places')).toHaveLength(3)
    })

    it('keeps the columns, their order and what leads to them when it is read again', async () => {
        const { view, choose, press, button, to } = await onLab({ '/setup/fields': lists('Open', 'Doing', 'Review', 'Closed') })
        await choose('board-place', '<b>Development</b>')
        await view.find('[aria-label=\"Remove Open\"]').trigger('click')
        await press('Add Open')
        await view.find('[aria-label=\"Remove Review\"]').trigger('click')
        await choose('board-event-0', 'Doing')
        await choose('board-event-4', 'Closed')
        await press('Show what is sent')
        await press('Read again')
        // What was shown is of the reading before.
        expect(button('Send and allow')).toBeUndefined()
        expect(listed(view)).toEqual(['Doing', 'Closed', 'Open'])
        expect(button('Add Review')).toBeTruthy()
        await press('Show what is sent')
        const [before, after] = to('/setup/preview').map((a) => a.body)
        expect(after).toEqual(before)
    })

    it('takes a list that is gone out of the columns and of what led to it', async () => {
        const { view, choose, press, all, to } = await onLab()
        await choose('board-place', '<b>Development</b>')
        await choose('board-event-0', 'Doing')
        await choose('board-event-4', 'Closed')
        all['/setup/fields'] = lists('Open', 'Closed')
        await press('Read again')
        expect(listed(view)).toEqual(['Open', 'Closed'])
        expect(view.find('#board-event-0').text()).toBe('No move')
        expect(view.find('#board-event-4').text()).toBe('Closed')
        await press('Show what is sent')
        expect(to('/setup/preview')[0].body).toMatchObject({ columns: ['Open', 'Closed'], moves: [{ event: 'merged', stage: '', column: 'Closed' }] })
    })

    it('begins anew when another board is chosen, also one whose field has the same key', async () => {
        const support = { ...development, id: '13', name: 'Support' }
        const { view, choose } = await onLab({ '/setup/places': { places: [development, support], more: false, error: '' } })
        await choose('board-place', '<b>Development</b>')
        await view.find('[aria-label=\"Remove Doing\"]').trigger('click')
        await choose('board-event-4', 'Closed')
        await choose('board-place', 'Support')
        expect(listed(view)).toEqual(['Open', 'Doing', 'Closed'])
        expect(view.find('#board-event-4').text()).toBe('No move')
    })

    it('hides the choices while it is read again or could not be, and has them back after', async () => {
        const { view, choose, press, button, text, all } = await onLab()
        await choose('board-place', '<b>Development</b>')
        await view.find('[aria-label=\"Remove Doing\"]').trigger('click')
        await choose('board-event-4', 'Closed')
        const hidden = () => {
            expect(view.find('#board-policy').exists()).toBe(false)
            expect(button('Show what is sent')).toBeUndefined()
        }
        all['/setup/fields'] = null
        await press('Read again')
        hidden()
        all['/setup/fields'] = { fields: [], error: 'GitLab does not answer.' }
        await press('Read again')
        expect(text()).toContain('GitLab does not answer.')
        hidden()
        all['/setup/fields'] = lists('Open', 'Doing', 'Closed')
        await press('Try again')
        expect(listed(view)).toEqual(['Open', 'Closed'])
        expect(view.find('#board-event-4').text()).toBe('Closed')
    })

    it('keeps the chosen field of several when it is read again, and nothing of one that is gone', async () => {
        const [first] = lists('Open', 'Doing', 'Closed').fields
        const other = { id: 'other', name: 'other', columns: [{ id: '51', name: 'Backlog', resolved: false }, { id: '52', name: 'Closed', resolved: false }], unfit: [] }
        const { view, choose, press, all } = await onLab({ '/setup/fields': { fields: [first, other], error: '' } })
        await choose('board-place', '<b>Development</b>')
        await choose('board-field', 'lists')
        await view.find('[aria-label=\"Remove Doing\"]').trigger('click')
        await choose('board-event-4', 'Closed')
        await press('Read again')
        expect(view.find('#board-field').text()).toContain('lists')
        expect(listed(view)).toEqual(['Open', 'Closed'])
        expect(view.find('#board-event-4').text()).toBe('Closed')
        // Another field begins anew, though it has a column of the same name.
        await choose('board-field', 'other')
        expect(listed(view)).toEqual(['Backlog', 'Closed'])
        expect(view.find('#board-event-4').text()).toBe('No move')
        await choose('board-event-4', 'Closed')
        all['/setup/fields'] = { fields: [first], error: '' }
        await press('Read again')
        expect(listed(view)).toEqual(['Open', 'Doing', 'Closed'])
        expect(view.find('#board-event-4').text()).toBe('No move')
    })

    it('says that nothing can be created from here only where Reel creates one', async () => {
        const byHand = { reason: 'Reel cannot add the section board to the end of the file.', byHand: true }
        const still = 'The steps below still make the section, for you to put into the file.'
        const lab = await onLab({ '/setup': start({ ...byHand, trackers: [youtrack, gitlab], kept: [] }) })
        expect(lab.text()).toContain(still)
        expect(lab.text()).not.toContain('can be created')
        const track = await setup({ '/setup': start(byHand) })
        await track.press('Set up a board')
        expect(track.text()).toContain(still + ' No project can be created from here until then.')
    })

    it('is not taken where its lists are of another kind, with the reason in words', async () => {
        const said = 'This board has lists by person, milestone, iteration or status. Choose a board whose lists are labels.'
        const { view, choose, text } = await onLab({ '/setup/fields': { fields: [], error: said } })
        await choose('board-place', '<b>Development</b>')
        expect(text()).toContain(said)
        expect(view.find('#board-policy').exists()).toBe(false)
        expect(view.findAll('th').map((h) => h.text())).toContain('Columns')
        expect(text()).not.toMatch(/field of/i)
    })
})

describe('a tracker the page knows nothing of', () => {
    it('is set up in its own words', async () => {
        const other: TrackerWords = {
            ...youtrack, kind: 'other', title: 'Other', name: 'Other', example: 'https://other.example.com', short: 'eng', shortForm: '^[a-z]{2,5}$', shortSays: 'Two to five small letters.',
            templates: [{ value: 'c1', name: 'Cycles' }, { value: 'f1', name: 'Flow' }], templated: 'Other makes the columns by it.', noun: 'space', none: 'Other shows no space.',
        }
        const { view, press, text, to, button } = await setup({ '/setup': start({ trackers: [other] }), '/setup/create': end(), '/setup/places': { places: [], more: false, error: '' } })
        await press('Set up a board')
        expect(view.find('#board-address').attributes('placeholder')).toBe('https://other.example.com')
        await view.find('#board-address').setValue(cloud)
        await flushPromises()
        expect(view.findAll('th').map((h) => h.text())).toContain('Space in Other')
        expect(text()).toContain('Other shows no space.')
        await press('Create a space')
        await view.find('#board-new-name').setValue('Shelf')
        await view.find('#board-new-short').setValue('Books')
        expect(button('Create the space in Other')!.attributes('disabled')).toBeDefined()
        expect(text()).toContain('as eng-1. Two to five small letters.')
        await view.find('#board-new-short').setValue('books')
        expect(text()).toContain('as books-1.')
        await view.find('#board-new-template').trigger('click')
        expect(view.findAll('[role="option"]').map((o) => o.text())).toEqual(['Cycles', 'Flow'])
        expect(text()).toContain('Other will have a new space Shelf (books) at')
        await press('Create the space in Other')
        expect(to('/setup/create').map((a) => a.body)).toEqual([{ address: cloud, name: 'Shelf', short: 'books', template: 'c1' }])
        expect(view.html()).not.toMatch(/YouTrack|Scrum|Kanban|BOOK|[Pp]roject in|a project/)
    })
})
