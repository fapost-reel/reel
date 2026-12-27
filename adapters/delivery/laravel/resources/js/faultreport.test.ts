import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import FaultReport from './components/FaultReport.vue'
import Rail from './components/Rail.vue'

const server = vi.hoisted(() => ({ ask: vi.fn(), tell: vi.fn() }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask, tell: server.tell }))
enableAutoUnmount(afterEach)

const draft = { text: 'Reel: 0.4.0\nSystem: macOS 15\n', empty: 'https://github.com/fapost-reel/reel/issues/new' }
const link = (text: string) => 'https://github.com/fapost-reel/reel/issues/new?title=T&body=' + encodeURIComponent(text)

const network = { fetch: vi.fn(), open: vi.fn(), beacon: vi.fn(), xhr: vi.fn() }
beforeEach(() => {
    vi.useFakeTimers()
    server.ask.mockReset().mockResolvedValue(draft)
    server.tell.mockReset().mockImplementation(async (_path: string, _signal: AbortSignal, body: { seq: number; text: string }) => ({ seq: body.seq, title: 'Fault report: ship network', warnings: [], link: link(body.text) }))
    for (const f of Object.values(network)) f.mockReset()
    vi.stubGlobal('fetch', network.fetch)
    vi.stubGlobal('XMLHttpRequest', network.xhr)
    vi.stubGlobal('open', network.open)
    Object.defineProperty(navigator, 'sendBeacon', { value: network.beacon, configurable: true })
})
afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
})

async function opened(props: { project: string; node?: string } = { project: 'p', node: 'n1' }) {
    const wrapper = mount(FaultReport, { props, attachTo: document.body })
    await wrapper.find('button').trigger('click')
    await flushPromises()
    return wrapper
}
const settle = async () => {
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
}

describe('the button in the rail', () => {
    it('is on every page, in a project or not, and opens the report in a window', async () => {
        const rail = mount(Rail, { attachTo: document.body, global: { stubs: { Link: true, teleport: true } } })
        expect(document.querySelector('[role="dialog"]')).toBeNull()
        await rail.find('button[aria-label="Report a fault"]').trigger('click')
        await flushPromises()
        expect(server.ask).toHaveBeenCalledWith('/report')
        expect(document.querySelector<HTMLTextAreaElement>('[role="dialog"] textarea')!.value).toBe(draft.text)
        ;[...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find((b) => b.textContent === 'Close')!.click()
        await flushPromises()
        expect(document.querySelector('[role="dialog"]')).toBeNull()
    })
})

describe('FaultReport', () => {
    it('sends nothing out by itself, opening, editing or checking', async () => {
        const w = await opened()
        await w.find('textarea').setValue(draft.text + 'It stopped at the review.')
        await settle()
        expect(network.fetch).not.toHaveBeenCalled()
        expect(network.open).not.toHaveBeenCalled()
        expect(network.beacon).not.toHaveBeenCalled()
        expect(network.xhr).not.toHaveBeenCalled()
        // The only calls are the draft and the check, through the page's own helpers to the same origin.
        expect(server.ask).toHaveBeenCalledWith('/projects/p/report?node=n1')
        expect(server.tell.mock.calls.every((c) => c[0] === '/projects/p/report/check')).toBe(true)
    })

    it('builds the link from the edit, not from the draft', async () => {
        const w = await opened()
        await settle()
        expect(w.find('a.open').attributes('href')).toBe(link(draft.text))
        await w.find('textarea').setValue('my own words')
        await settle()
        expect(w.find('a.open').attributes('href')).toBe(link('my own words'))
    })

    it('gives the link again when the panel was closed and opened with the same draft', async () => {
        const w = await opened()
        await settle()
        await w.findAll('button').find((b) => b.text() === 'Close')!.trigger('click')
        await w.find('button').trigger('click')
        await flushPromises()
        await settle()
        expect(w.find('a.open').attributes('href')).toBe(link(draft.text))
    })

    it('can be asked again, or closed, when the draft could not be read', async () => {
        server.ask.mockRejectedValueOnce(new Error('gone'))
        const w = await opened()
        expect(w.find('[role=alert]').text()).toContain('could not make the report')
        expect(w.findAll('button').map((b) => b.text())).toEqual(['Try again', 'Close'])
        await w.find('button').trigger('click')
        await flushPromises()
        await settle()
        expect(w.find('a.open').attributes('href')).toBe(link(draft.text))
        expect(w.text()).toContain("The issue's title: Fault report: ship network")
    })

    it('opens the link in a tab without the referrer or the opener', async () => {
        const w = await opened()
        await settle()
        const a = w.find('a.open')
        expect(a.element.tagName).toBe('A')
        expect(a.attributes('target')).toBe('_blank')
        expect(a.attributes('rel')).toBe('noopener noreferrer')
        expect(a.attributes('href')!.startsWith('https://github.com/fapost-reel/reel/issues/new')).toBe(true)
    })

    it('hides the link while the check is pending and after the text moved on', async () => {
        const waiting: ((v: unknown) => void)[] = []
        server.tell.mockImplementation((_p: string, _s: AbortSignal, body: { seq: number; text: string }) => new Promise((resolve) => waiting.push(() => resolve({ seq: body.seq, title: 'Fault report: ship network', warnings: [], link: link(body.text) }))))
        const w = await opened()
        expect(w.find('a.open').exists()).toBe(false)
        await vi.advanceTimersByTimeAsync(300)
        expect(w.find('a.open').exists()).toBe(false)
        // A new edit while the first check is in flight; the first answer arrives late and is dropped.
        await w.find('textarea').setValue('second')
        await vi.advanceTimersByTimeAsync(300)
        waiting[0](null)
        await flushPromises()
        expect(w.find('a.open').exists()).toBe(false)
        waiting[1](null)
        await flushPromises()
        expect(w.find('a.open').attributes('href')).toBe(link('second'))
    })

    it('never shows a link for older text when the edit changes before the answer', async () => {
        const w = await opened()
        await settle()
        await w.find('textarea').setValue('newer')
        await flushPromises()
        // The old answer is still held; the text moved on, so no link stands.
        expect(w.find('a.open').exists()).toBe(false)
    })

    it('lists the warnings and keeps the link', async () => {
        server.tell.mockImplementation(async (_p: string, _s: AbortSignal, body: { seq: number; text: string }) => ({ seq: body.seq, warnings: ['The text holds your home folder.'], link: link(body.text) }))
        const w = await opened()
        await settle()
        expect(w.text()).toContain('The text holds your home folder.')
        expect(w.find('a.open').exists()).toBe(true)
    })

    it('offers Copy and an empty issue when the link is too long', async () => {
        server.tell.mockImplementation(async (_p: string, _s: AbortSignal, body: { seq: number }) => ({ seq: body.seq, warnings: [], link: '' }))
        const writeText = vi.fn().mockResolvedValue(undefined)
        Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
        const w = await opened()
        await settle()
        expect(w.find('a.open').exists()).toBe(false)
        const copy = w.findAll('button').find((b) => b.text() === 'Copy')!
        await copy.trigger('click')
        await flushPromises()
        expect(writeText).toHaveBeenCalledWith(draft.text)
        expect(w.find('a[href="' + draft.empty + '"]').attributes('rel')).toBe('noopener noreferrer')
    })

    it('says when the check failed, hides the link and keeps Copy', async () => {
        server.tell.mockRejectedValue(new Error('Reel answered 500.'))
        const w = await opened()
        await settle()
        expect(w.text()).toContain('Could not check the text; read it yourself')
        expect(w.find('a.open').exists()).toBe(false)
        expect(w.findAll('button').some((b) => b.text() === 'Copy')).toBe(true)
    })

    it('says nothing was sent when the draft cannot be made', async () => {
        server.ask.mockRejectedValue(new Error('no'))
        const w = await opened()
        expect(w.text()).toContain('Nothing was sent')
    })
})
