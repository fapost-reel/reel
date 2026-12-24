import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import NewTask from './pages/NewTask.vue'
import { issueTaskId } from './taskId'
import type { Frame, IssueAnswer, Tracker } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn(), reload: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)

interface Asked { path: string; body: unknown; signal: AbortSignal; answer: (a: Partial<IssueAnswer>) => Promise<void>; fail: (e: Error) => Promise<void> }
let asked: Asked[] = []
beforeEach(() => {
    sessionStorage.clear()
    vi.mocked(router.post).mockReset()
    vi.mocked(router.reload).mockReset()
    asked = []
    vi.stubGlobal('fetch', (path: string, init: RequestInit) =>
        new Promise((resolve, reject) => {
            const signal = init.signal!
            signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
            asked.push({
                path, signal, body: JSON.parse(init.body as string),
                answer: async (a) => {
                    resolve({ ok: true, json: async () => ({ state: 'found', message: '', number: '', title: '', goal: '', notes: [], ...a }) })
                    await flushPromises()
                },
                fail: async (e) => { reject(e); await flushPromises() },
            })
        }))
})
afterEach(() => vi.unstubAllGlobals())

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'pull_request' },
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const ready: Tracker = {
    state: 'ready', why: '', command: ['tracker-mcp', '--read-only'], tools: ['get_issue'], hosts: ['tracker.example.com'], reads: ['~/.config/tracker-mcp'], digest: 'd1', pattern: '[A-Z]+-[0-9]+',
}
const show = (tracker: Partial<Tracker> | null = {}) =>
    mount(NewTask, { props: { ...frame, routes: { error: '', classes: [] }, queued: null, startable: '', ...(tracker ? { tracker: { ...ready, ...tracker } } : {}) }, attachTo: document.body })
type Page = ReturnType<typeof show>

const strip = (page: Page) => page.find('.issue-field')
const button = (page: Page, text: string) => page.findAll('button').find((b) => b.text() === text)
const value = (page: Page, name: string) => page.find<HTMLInputElement>('[name="' + name + '"]').element.value
const form = (page: Page) => ['title', 'id', 'goal'].map((name) => value(page, name))
const field = (page: Page) => page.find<HTMLInputElement>('[name="issue"]')
const found = { number: 'SRD-12', title: 'Fix the login', goal: 'Issue SRD-12\n\nPeople cannot sign in.', notes: ['Read SRD-12 with 2 comments.', 'Reel cannot tell.'] }
const filled = ['Fix the login', 'SRD-12-fix-the-login', found.goal]
async function read(page: Page, text = 'SRD-12') {
    await field(page).setValue(text)
    await button(page, 'Read issue')!.trigger('click')
    return asked[asked.length - 1]
}

describe('the strip before there is anything to read', () => {
    it('is not there for a page that has no word of a tracker', () => {
        expect(strip(show(null)).exists()).toBe(false)
    })

    it('says in one line what is lacking, and that the form works without it', () => {
        const text = strip(show({ state: 'none', why: 'This project has no .reel/tracker.md in the checkout\'s commit.' })).text()
        expect(text).toContain('From an issue:')
        expect(text).toContain('.reel/tracker.md')
        expect(text).toContain('The form works without it.')
        expect(field(show({ state: 'none' })).exists()).toBe(false)
    })

    it.each(['invalid', 'off'] as const)('says why when it is %s', (state) => {
        const page = show({ state, why: 'Tools is empty: name them.' })
        expect(strip(page).text()).toContain('Tools is empty: name them.')
        expect(field(page).exists()).toBe(false)
    })

    it('shows all four lists before a person allows them, and sends the digest they saw', async () => {
        const page = show({ state: 'consent' })
        const text = strip(page).text()
        for (const part of ['Reel would start this program on your computer to read issues', 'tracker-mcp --read-only', 'get_issue', 'tracker.example.com', '~/.config/tracker-mcp', 'read only', 'renews itself']) {
            expect(text).toContain(part)
        }
        expect(field(page).exists()).toBe(false)
        await button(page, 'Allow')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/tracker', { digest: 'd1' }]])
        vi.mocked(router.post).mock.lastCall![2]!.onError!({ action: 'The file has changed, so it is shown anew.' })
        await flushPromises()
        expect(strip(page).find('[role="alert"]').text()).toContain('has changed')
    })

    it('says "none" for hosts and files that are not named', () => {
        const text = strip(show({ state: 'consent', hosts: [], reads: [] })).text()
        expect(text.match(/none/g)).toHaveLength(2)
    })
})

describe('reading', () => {
    it('starts only on the button: Enter does nothing', async () => {
        const page = show()
        await field(page).setValue('SRD-12')
        await field(page).trigger('keydown', { key: 'Enter' })
        await field(page).trigger('keyup', { key: 'Enter' })
        expect(asked).toHaveLength(0)
        expect(page.find('form').exists()).toBe(false)
        expect(strip(page).text()).toContain('Reading spends tokens')
    })

    it('sends one request however often the button is pressed, and can be stopped', async () => {
        const page = show()
        const first = await read(page)
        expect([first.path, first.body]).toEqual(['/projects/p/tasks/issue', { issue: 'SRD-12' }])
        const again = page.findAll('button').find((b) => b.text().startsWith('Read issue'))!
        expect(again.attributes('disabled')).toBeDefined()
        await again.trigger('click')
        expect(asked).toHaveLength(1)
        expect(strip(page).find('[role="status"]').text()).toBe('Reading SRD-12…')
        await button(page, 'Stop')!.trigger('click')
        await flushPromises()
        expect(first.signal.aborted).toBe(true)
        expect(strip(page).find('[role="alert"]').exists()).toBe(false)
        expect(button(page, 'Read issue')!.attributes('disabled')).toBeUndefined()
    })

    it.each(['pagehide', 'unmount'])('is aborted on %s', async (how) => {
        const page = show()
        const request = await read(page)
        if (how === 'pagehide') window.dispatchEvent(new Event('pagehide'))
        else page.unmount()
        expect(request.signal.aborted).toBe(true)
    })

    it('names no link while it goes', async () => {
        const page = show()
        await read(page, 'https://tracker.example.com/issue/SRD-12')
        expect(strip(page).find('[role="status"]').text()).toBe('Reading the issue…')
    })

    it('fills an empty form, keeps priority and route, and starts nothing', async () => {
        const page = show()
        await page.find('[data-field="priority"] button').trigger('click')
        await (await read(page)).answer(found)
        expect(form(page)).toEqual(filled)
        expect(page.find('[data-field="priority"] [aria-pressed="true"]').text()).toBe('0')
        expect(page.find('[data-field="depth"] [aria-pressed="true"]').text()).toBe('My setting')
        expect(strip(page).text()).toContain('Read SRD-12 with 2 comments.')
        expect(strip(page).text()).toContain('Other people wrote this. Read all of it before you start.')
        expect(router.post).not.toHaveBeenCalled()
        expect(asked).toHaveLength(1)
    })

    it.each(['title', 'id', 'goal'])('asks before it replaces a %s typed meanwhile', async (name) => {
        const page = show()
        const request = await read(page)
        await page.find('[name="' + name + '"]').setValue('typed')
        const before = form(page)
        await request.answer(found)
        expect(form(page)).toEqual(before)
        expect(strip(page).text()).toContain('The form already holds something.')
        await button(page, 'Keep mine')!.trigger('click')
        expect(form(page)).toEqual(before)
        expect(button(page, 'Replace the form')).toBeUndefined()
        await (await read(page)).answer(found)
        await button(page, 'Replace the form')!.trigger('click')
        expect(form(page)).toEqual(filled)
        expect(strip(page).text()).toContain('Other people wrote this.')
    })

    it('keeps the summary until the form is cleared', async () => {
        const page = show()
        await (await read(page)).answer(found)
        await page.find('[name="title"]').setValue('Mine now')
        expect(strip(page).text()).toContain('Other people wrote this.')
        for (const name of ['title', 'id', 'goal']) await page.find('[name="' + name + '"]').setValue('')
        expect(strip(page).text()).not.toContain('Other people wrote this.')
    })

    it('keeps the summary as long as the draft, over a reload of the page', async () => {
        const page = show()
        await (await read(page)).answer(found)
        page.unmount()
        const again = show()
        expect(strip(again).text()).toContain('Other people wrote this.')
        expect(strip(again).text()).toContain('Read SRD-12 with 2 comments.')
        for (const name of ['title', 'id', 'goal']) await again.find('[name="' + name + '"]').setValue('')
        again.unmount()
        await show().find('[name="title"]').setValue('New')
        expect(document.body.textContent).not.toContain('Other people wrote this.')
    })

    it('forgets what waited to replace the form when another issue is read', async () => {
        const page = show()
        await page.find('[name="title"]').setValue('Mine')
        await (await read(page)).answer(found)
        await read(page, 'SRD-13')
        expect(button(page, 'Replace the form')).toBeUndefined()
    })

    it('says a refusal in place and leaves the form and the field', async () => {
        const page = show()
        await page.find('[name="goal"]').setValue('Mine.')
        const before = form(page)
        await (await read(page)).answer({ state: 'refused', message: 'The tracker has no issue SRD-12.' })
        expect(strip(page).find('[role="alert"]').text()).toBe('The tracker has no issue SRD-12.')
        expect(form(page)).toEqual(before)
        expect(field(page).element.value).toBe('SRD-12')
        expect(router.reload).not.toHaveBeenCalled()
    })

    it('shows what is to be allowed anew when a yes is missing', async () => {
        const page = show()
        await (await read(page)).answer({ state: 'consent', message: 'Allow it.' })
        expect(router.reload).toHaveBeenCalledWith({ only: ['tracker'] })
    })

    it.each([[new TypeError('down'), 'does not answer'], [new Error('500'), 'Reload the page']])('says what to do when the request fails', async (error, said) => {
        const page = show()
        await (await read(page)).fail(error)
        expect(strip(page).find('[role="alert"]').text()).toContain(said)
        expect(button(page, 'Read issue')!.attributes('disabled')).toBeUndefined()
    })
})

describe('the goal', () => {
    it('grows with its text from 5 rows to 24', async () => {
        const page = show()
        const goal = page.find('[name="goal"]')
        expect(goal.attributes('rows')).toBe('5')
        await goal.setValue('a\n'.repeat(11))
        expect(goal.attributes('rows')).toBe('12')
        await goal.setValue('word '.repeat(200))
        expect(Number(goal.attributes('rows'))).toBeGreaterThan(10)
        await goal.setValue('a\n'.repeat(100))
        expect(goal.attributes('rows')).toBe('24')
    })
})

describe('the id of a task made of an issue', () => {
    it('keeps the number as it is and cuts the title at a word', () => {
        expect(issueTaskId('SRD-12', 'Fix the Login')).toBe('SRD-12-fix-the-login')
        expect(issueTaskId('123', '')).toBe('123')
        expect(issueTaskId('SRD-12', '!!!')).toBe('SRD-12')
        const long = issueTaskId('SRD-12', 'word '.repeat(30))
        expect(long.length).toBeLessThanOrEqual(60)
        expect(long).toBe('SRD-12-' + 'word-'.repeat(9) + 'word')
        expect(issueTaskId('SRD-12', 'a'.repeat(80))).toBe('SRD-12')
    })
})

describe('the card of what was read', () => {
    const read1 = { ...found, card: 'c1' }
    const create = (page: Page) => button(page, 'Add to queue')!.trigger('click')
    const sent = () => vi.mocked(router.post).mock.calls.at(-1)![1] as Record<string, unknown>

    it('goes with the draft it filled, and over a reload of the page', async () => {
        const page = show()
        await (await read(page)).answer(read1)
        page.unmount()
        await create(show())
        expect(sent().card).toBe('c1')
    })

    it('is not sent for a reading the person did not take', async () => {
        const page = show()
        await page.find('[name="title"]').setValue('Mine')
        await (await read(page)).answer(read1)
        await button(page, 'Keep mine')!.trigger('click')
        await create(page)
        expect(sent()).not.toHaveProperty('card')
    })

    it('goes with one that replaces the form, and not past an emptied one', async () => {
        const page = show()
        await page.find('[name="title"]').setValue('Mine')
        await (await read(page)).answer(read1)
        await button(page, 'Replace the form')!.trigger('click')
        await create(page)
        expect(sent().card).toBe('c1')
        page.unmount()
        const again = show()
        for (const name of ['title', 'id', 'goal']) await again.find('[name="' + name + '"]').setValue('')
        await again.find('[name="title"]').setValue('Another')
        await again.find('[name="goal"]').setValue('Else.')
        await create(again)
        expect(sent()).not.toHaveProperty('card')
    })

    it('brings the issue with its comments to the agent of the dialog', async () => {
        const page = show()
        const goal = 'Issue SRD-12\n\nPeople cannot sign in.\n\nComments:\n\nAnn:\nOn the phone too.'
        await (await read(page)).answer({ ...read1, goal })
        await button(page, 'Discuss with the agent')!.trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.path).toBe('/projects/p/tasks/dialog')
        expect(asked.at(-1)!.body).toMatchObject({ goal })
    })
})
