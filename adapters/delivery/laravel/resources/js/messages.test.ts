import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Messages from './components/Messages.vue'
import TopBar from './components/TopBar.vue'
import { moment } from './format'
import type { Bot, Messages as Props } from './settings'

const answers = vi.hoisted(() => ({ tell: vi.fn(), reload: vi.fn() }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), tell: answers.tell }))
vi.mock('./socket', () => ({ reload: answers.reload }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    answers.reload.mockReset()
    answers.tell.mockReset().mockResolvedValue({ error: '', chats: [{ id: '7', name: 'Ada, private chat' }] })
})

const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const missing: Bot = { state: 'missing', saved: null, reason: '' }
const notices = (more: Partial<Props> = {}): Props => ({
    reason: '', mac: true, autopilot: true, manual: false,
    chat: { id: '', name: '' }, telegram: null, desktop: null, ...more,
})
const saved = { state: 'saved' as const, saved: '2026-12-25T09:00:00Z', reason: '' }
const button = (page: ReturnType<typeof mount>, label: string) => page.findAll('button').find((b) => b.text() === label)!

describe('the messages of This Mac', () => {
    it('clears the token as it is sent, and keeps it nowhere on the page', async () => {
        const page = mount(Messages, { props: { notices: notices(), bot: missing } })
        const field = page.find('input[type="password"]')
        await field.setValue('typed-by-hand')
        await page.find('form').trigger('submit')
        expect(sent()).toEqual([['/machine/telegram/token', { password: 'typed-by-hand' }]])
        expect((field.element as HTMLInputElement).value).toBe('')
        expect(page.html()).not.toContain('typed-by-hand')
        expect(page.text()).toContain('Save the bot first')
    })

    it('names all that macOS tells of', () => {
        expect(mount(Messages, { props: { notices: notices(), bot: missing } }).text()).toContain('when a run waits for you or your review is asked for')
    })

    it('has the person choose a chat that was found', async () => {
        const page = mount(Messages, { props: { notices: notices(), bot: saved } })
        await button(page, 'Find my chat').trigger('click')
        await flushPromises()
        expect(sent()).toEqual([])
        await button(page, 'Use').trigger('click')
        expect(sent()).toEqual([['/machine/telegram/chat', { chat: '7', name: 'Ada, private chat' }]])
    })

    it('says a refusal of another row under that row alone', async () => {
        vi.mocked(router.post).mockImplementation((_path, _data, options) => {
            options?.onError?.({ telegram_token: 'This has not the form of a bot token.' })
            options?.onFinish?.({} as never)
        })
        const page = mount(Messages, { props: { notices: notices(), bot: missing } })
        await page.find('input[type="password"]').setValue('abc')
        await page.find('form').trigger('submit')
        expect(page.findAll('[role="alert"]').map((a) => a.text())).toEqual(['This has not the form of a bot token.'])
    })

    it('ends a request that waits when the page is left, and can ask again', async () => {
        const signals: AbortSignal[] = []
        answers.tell.mockImplementation((_path: string, signal: AbortSignal) => {
            signals.push(signal)
            return new Promise(() => {})
        })
        const page = mount(Messages, { props: { notices: notices(), bot: missing } })
        await button(page, 'Show a test').trigger('click')
        window.dispatchEvent(new Event('pagehide'))
        expect(signals[0]!.aborted).toBe(true)
        const again = mount(Messages, { props: { notices: notices(), bot: missing } })
        window.dispatchEvent(new Event('pagehide'))
        await button(again, 'Show a test').trigger('click')
        expect(signals[1]!.aborted).toBe(false)
    })

    it('dates a refusal of macOS, and asks for it anew after a test that was shown', async () => {
        const at = '2026-12-26T14:02:00Z'
        const desktop = { state: 'failed' as const, reason: 'macOS does not allow it', where: 'shop · fix-login', at }
        const page = mount(Messages, { props: { notices: notices({ desktop }), bot: missing } })
        expect(page.find('p.tone-fail').text()).toContain(moment(at))
        await button(page, 'Show a test').trigger('click')
        await flushPromises()
        expect(answers.reload).toHaveBeenCalledWith(['notices'])
    })

    it('says why nothing is sent', () => {
        const page = mount(Messages, { props: { notices: notices({ reason: 'Runs need macOS.' }), bot: missing } })
        expect(page.find('table').exists()).toBe(false)
        expect(page.text()).toContain('Runs need macOS.')
    })
})

describe('the warning over a page', () => {
    const frame = (state: 'failed' | 'unknown') => ({
        projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
        runs: [], now: '2026-12-25T14:05:00Z',
        notice: { state, reason: 'no connection to Telegram', where: 'shop · fix-login', at: '2026-12-25T14:02:00Z' },
    })

    it('says what did not go out and leads to This Mac', () => {
        const page = mount(TopBar, { props: { frame: frame('failed'), connection: 'live', list: false } })
        expect(page.find('.banner.fails').text()).toContain('A Telegram message did not go out. shop · fix-login')
        expect(page.find('.banner.fails a').attributes('href')).toBe('/projects/p/machine')
    })

    it('does not say that one did not go out where that is not known', () => {
        const page = mount(TopBar, { props: { frame: frame('unknown'), connection: 'live', list: false, machine: true } })
        expect(page.find('.banner.unsure').text()).toContain('It is not known whether')
        expect(page.find('.banner.unsure').text()).toContain('Reel does not send it twice.')
        expect(page.find('.banner.unsure a').exists()).toBe(false)
    })
})
