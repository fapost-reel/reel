import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Project from './pages/Project.vue'
import type { CheckAnswer, IssueSeen, Run, Tracker } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn(), reload: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)

interface Asked { path: string; signal: AbortSignal; answer: (a: Partial<CheckAnswer>) => Promise<void>; fail: (e: Error) => Promise<void> }
let asked: Asked[] = []
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    vi.mocked(router.reload).mockReset()
    asked = []
    vi.stubGlobal('fetch', (path: string, init: RequestInit) =>
        new Promise((resolve, reject) => {
            const signal = init.signal!
            signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
            asked.push({
                path, signal,
                answer: async (a) => {
                    resolve({ ok: true, json: async () => ({ state: 'same', message: '', changes: [], unsure: [], ...a }) })
                    await flushPromises()
                },
                fail: async (e) => { reject(e); await flushPromises() },
            })
        }))
})
afterEach(() => vi.unstubAllGlobals())

const at = new Date(Date.UTC(2026, 0, 3, 12)).toISOString()
const run: Run = {
    id: 'r1', task: 'SRD-12-login', class: 'T1', mode: 'manual', status: 'completed', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at, strip: [], baseCommit: 'abc', readAt: at,
    stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '',
    reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null,
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
}
const seen: IssueSeen = { number: 'SRD-12', readAt: at, why: '' }
const consent: Tracker = {
    state: 'consent', why: '', command: ['tracker-mcp'], tools: ['get_issue'], hosts: [], reads: [], digest: 'd1', pattern: '[A-Z]+-[0-9]+',
}

const show = (props: { issue?: IssueSeen | null; tracker?: Tracker } = {}) =>
    mount(Project, {
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], decided: [], decidedCount: 0, now: at, run, node: null, waiting: null,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false }, issue: seen, ...props,
        },
        attachTo: document.body,
    })
type Page = ReturnType<typeof show>
const block = (page: Page) => page.find('.issue-change')
const button = (page: Page, text: string) => block(page).findAll('button').find((b) => b.text() === text)
const press = async (page: Page) => {
    await button(page, 'Check for changes')!.trigger('click')
    return asked[asked.length - 1]
}

describe('the issue of a task on the run page', () => {
    it('is not there for a task without one', () => {
        expect(block(show({ issue: null })).exists()).toBe(false)
    })

    it('says in words that nothing was kept, and offers no check', () => {
        const page = show({ issue: { number: 'SRD-12', readAt: null, why: 'What it said was not kept.' } })
        expect(block(page).text()).toBe('Issue SRD-12. What it said was not kept.')
        expect(block(page).find('button').exists()).toBe(false)
    })

    it('says when it was read, and reads nothing by itself', async () => {
        const page = show()
        expect(block(page).text()).toContain('Issue SRD-12, read for this task')
        expect(block(page).find('time').attributes('datetime')).toBe(at)
        expect(block(page).text()).toContain('Checking spends tokens. The brief stays as it is.')
        await page.setProps({ now: new Date(Date.UTC(2026, 0, 3, 13)).toISOString(), run: { ...run, reason: 'x' } })
        expect(asked).toHaveLength(0)
        expect(page.find('form').exists()).toBe(false)
    })

    it('sends one request, can be stopped, and says nothing of a stopped one', async () => {
        const page = show()
        const first = await press(page)
        expect(first.path).toBe('/projects/p/tasks/SRD-12-login/issue')
        expect(button(page, 'Check for changes')!.attributes('disabled')).toBeDefined()
        await button(page, 'Check for changes')!.trigger('click')
        expect(asked).toHaveLength(1)
        expect(block(page).find('[role="status"]').text()).toBe('Reading SRD-12…')
        await button(page, 'Stop')!.trigger('click')
        await flushPromises()
        expect(first.signal.aborted).toBe(true)
        expect(block(page).find('[role="alert"], [role="status"]').exists()).toBe(false)
    })

    it.each(['pagehide', 'unmount', 'another task'])('is aborted on %s', async (how) => {
        const page = show()
        const request = await press(page)
        if (how === 'pagehide') window.dispatchEvent(new Event('pagehide'))
        else if (how === 'unmount') page.unmount()
        else await page.setProps({ run: { ...run, id: 'r2', task: 'SRD-13' }, issue: { ...seen, number: 'SRD-13' } })
        await flushPromises()
        expect(request.signal.aborted).toBe(true)
        if (how === 'another task') {
            await request.answer({ message: 'SRD-12 has changed.' })
            expect(block(page).text()).not.toContain('SRD-12')
        }
    })

    it('forgets the answer of another task', async () => {
        const page = show()
        await (await press(page)).answer({ state: 'changed', message: 'SRD-12 has changed.' })
        await page.setProps({ run: { ...run, id: 'r2', task: 'SRD-13' }, issue: { ...seen, number: 'SRD-13' } })
        expect(block(page).text()).not.toContain('has changed')
    })

    it('shows what changed with then and now, as text and never as markup', async () => {
        const page = show()
        await (await press(page)).answer({
            state: 'changed', message: 'SRD-12 has changed since it was read for this task.',
            changes: [
                { what: 'Title', kind: 'edited', then: '<img src=x onerror=alert(1)>', now: '<script>alert(2)</script>', hidden: false },
                { what: 'Comment by Ann, 10:00', kind: 'new', then: '', now: 'New words.', hidden: false },
                { what: 'Comment by Bob', kind: 'removed', then: 'Old words.', now: '', hidden: false },
                { what: 'Comment by Cid', kind: 'edited', then: '', now: '', hidden: true },
            ],
            unsure: ['Description was not compared.'],
        })
        const text = block(page).text()
        for (const part of ['has changed since', 'Edited', 'New', 'Removed', '<img src=x onerror=alert(1)>', '<script>alert(2)</script>', 'New words.', 'Old words.',
            'Its visibility is limited: read it in the tracker.', 'What Reel cannot tell', 'Description was not compared.']) expect(text).toContain(part)
        expect(block(page).find('img').exists()).toBe(false)
        expect(block(page).find('script').exists()).toBe(false)
        const texts = block(page).findAll('.issue-text')
        expect(texts.map((t) => t.attributes('aria-label'))).toEqual([
            'Title, then', 'Title, now', 'Comment by Ann, 10:00, now', 'Comment by Bob, then',
        ])
        for (const t of texts) expect(t.attributes('tabindex')).toBe('0')
    })

    it('keeps "not changed" grey', async () => {
        const page = show()
        await (await press(page)).answer({ message: 'SRD-12 has not changed since it was read for this task.' })
        expect(block(page).text()).toContain('has not changed')
        expect(block(page).html()).not.toContain('tone-ok')
        expect(block(page).text()).not.toContain('What Reel cannot tell')
    })

    it('says a refusal and a failed request in place', async () => {
        const page = show()
        await (await press(page)).answer({ state: 'refused', message: 'The tracker did not answer.' })
        expect(block(page).find('[role="alert"]').text()).toBe('The tracker did not answer.')
        await (await press(page)).fail(new TypeError('down'))
        expect(block(page).find('[role="alert"]').text()).toContain('does not answer')
    })

    it('asks for the yes, and after it reads nothing until the button is pressed', async () => {
        const page = show()
        await (await press(page)).answer({ state: 'consent', message: 'Allow it.' })
        expect(router.reload).toHaveBeenCalledWith({ only: ['tracker'] })
        await page.setProps({ tracker: consent })
        expect(block(page).text()).toContain('tracker-mcp')
        await button(page, 'Allow')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/tracker', { digest: 'd1' }]])
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onSuccess!({} as never)
        options.onFinish!({} as never)
        await flushPromises()
        expect(button(page, 'Allow')).toBeUndefined()
        expect(asked).toHaveLength(1)
    })

    it('keeps the words of a refused yes, also when the block is shown anew or not at all', async () => {
        const page = show()
        await (await press(page)).answer({ state: 'consent', message: 'Allow it.' })
        await page.setProps({ tracker: consent })
        vi.mocked(router.reload).mockReset()
        await button(page, 'Allow')!.trigger('click')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ action: 'The file has changed, so it is shown anew.' })
        options.onFinish!({} as never)
        await flushPromises()
        expect(router.reload).toHaveBeenCalledWith({ only: ['tracker'] })
        await page.setProps({ tracker: { ...consent, digest: 'd2' } })
        expect(block(page).find('[role="alert"]').text()).toContain('has changed')
        expect(button(page, 'Allow')).toBeDefined()
        await page.setProps({ tracker: { ...consent, state: 'invalid', why: 'Broken.' } })
        expect(block(page).find('[role="alert"]').text()).toContain('has changed')
        expect(button(page, 'Allow')).toBeUndefined()
        expect(asked).toHaveLength(1)
    })
})
