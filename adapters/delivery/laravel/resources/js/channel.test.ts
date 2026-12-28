import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { slackApp, slackScopes, type Channel, type ChannelMessage } from './channel'
import ChannelPanel from './components/ChannelPanel.vue'
import SlackToken from './components/SlackToken.vue'
import type { Bot } from './settings'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
}))
enableAutoUnmount(afterEach)
beforeEach(() => vi.mocked(router.post).mockReset())

const message = (over: Partial<ChannelMessage> = {}): ChannelMessage => ({
    seq: 41, moment: 'opened', state: 'asks', text: 'Please look\nhttps://example.invalid/1', channel: 'backend', team: 'Acme', as: 'Olena',
    private: false, shared: false, place: 'https://acme.slack.com/archives/C1', link: '', why: '', looked: false, at: '2026-12-27T10:00:00', ...over,
})
const channel = (over: Partial<Channel> = {}): Channel => ({ ask: null, sent: [], over: false, read: true, replies: 0, more: false, lastReply: null, reactions: [], unread: '', unreadAt: null, ...over })
const panel = (over: Partial<Channel> = {}, busy = false) => mount(ChannelPanel, { props: { channel: channel(over), busy } })
type View = ReturnType<typeof panel>
const said = (view: View) => view.text().replace(/\s+/g, ' ')
const button = (view: ReturnType<typeof mount>, label: string) => view.findAll('button').find((b) => b.text() === label)!
const typed = (view: View) => (view.find('textarea').element as HTMLTextAreaElement).value

describe('a message to the team', () => {
    it('says where it goes and as whom, and sends what stands in the field', async () => {
        const view = panel({ ask: message() })
        expect(said(view)).toContain('Request to #backend in Acme, as Olena')
        expect(said(view)).not.toContain('another company')
        expect(typed(view)).toBe('Please look\nhttps://example.invalid/1')
        await view.find('textarea').setValue('My own words')
        await button(view, 'Send').trigger('click')
        await button(view, 'Skip').trigger('click')
        expect(view.emitted('answer')).toEqual([[{ ask: 41, do: 'send', text: 'My own words' }], [{ ask: 41, do: 'skip', text: '' }]])
        await view.find('textarea').setValue(' \n')
        expect(button(view, 'Send').attributes('disabled')).toBeDefined()
    })

    it('says that people of another company read the channel, and that it is private', () => {
        const view = panel({ ask: message({ shared: true }) })
        const warning = view.findAll('p').find((p) => p.text() === 'People of another company read this channel.')!
        // Amber is what waits for the person, and a colour never stands alone.
        expect(warning.find('.icon').exists()).toBe(true)
        expect(warning.classes()).not.toContain('tone-wait')
        expect(said(panel({ ask: message({ private: true }) }))).toContain('The channel is private.')
    })

    it('keeps what was typed while the page is refreshed, and drops it with its question', async () => {
        const view = panel({ ask: message() })
        await view.find('textarea').setValue('My own words')
        await view.setProps({ channel: channel({ ask: message({ state: 'failed', why: 'you are not in this channel' }) }) })
        expect(typed(view)).toBe('My own words')
        expect(view.find('[role="alert"]').text()).toBe('Not sent: you are not in this channel')
        expect(view.find('[role="alert"] .icon').exists()).toBe(true)
        await view.setProps({ channel: channel({ ask: message({ seq: 50, moment: 'merged', text: 'It is in' }) }) })
        expect(typed(view)).toBe('It is in')
    })

    it('lets nobody press while it is sent', () => {
        const view = panel({ ask: message({ state: 'sending' }) })
        expect(view.findAll('button').map((b) => b.attributes('disabled'))).toEqual(['', ''])
        expect(view.find('textarea').attributes('disabled')).toBeDefined()
    })

    it('offers no second sending while nobody knows whether it arrived', async () => {
        const view = panel({ ask: message({ state: 'unknown' }) })
        expect(said(view)).toContain('Slack did not confirm it. Reel looks for it in the channel.')
        expect(view.find('textarea').exists()).toBe(false)
        expect(view.findAll('button').map((b) => b.text())).toEqual(['It arrived', 'It did not arrive'])
        await button(view, 'It arrived').trigger('click')
        await button(view, 'It did not arrive').trigger('click')
        expect(view.emitted('answer')).toEqual([[{ ask: 41, do: 'arrived', text: '' }], [{ ask: 41, do: 'lost', text: '' }]])
        await view.setProps({ channel: channel({ ask: message({ state: 'unknown', looked: true }) }) })
        expect(said(view)).toContain('did not find it, but it may be there')
        expect(view.find('a').attributes('href')).toBe('https://acme.slack.com/archives/C1')
    })

    it('shows what was sent, and only numbers of what the team did', () => {
        const sent = message({ state: 'sent', link: 'https://acme.slack.com/archives/C1/p1' })
        const view = panel({ sent: [sent], replies: 3, lastReply: '2026-12-27T11:00:00', reactions: [{ name: 'eyes', count: 2 }] })
        expect(said(view)).toContain(':eyes: 2 · 3 replies, the last at 27 Dec, 11:00')
        expect(view.find('a').attributes('href')).toBe('https://acme.slack.com/archives/C1/p1')
        expect(view.findAll('button')).toHaveLength(0)
        expect(said(panel({ sent: [sent], replies: 1, lastReply: '2026-12-27T11:00:00' }))).toContain('1 reply, the last')
    })

    it('tells a thread nobody read from one nobody answered, and does not count a long one to its end', () => {
        const sent = message({ state: 'sent', link: 'https://acme.slack.com/archives/C1/p1' })
        expect(said(panel({ sent: [sent] }))).toContain('No reply or reaction yet')
        expect(said(panel({ sent: [sent], read: false }))).toContain('Not read yet')
        expect(said(panel({ sent: [{ ...sent, moment: 'merged' }] }))).not.toContain('yet')
        // It arrived by the person's word: Reel does not know where it stands.
        expect(said(panel({ sent: [{ ...sent, link: '' }], read: false }))).not.toContain('yet')
        // The pull request is merged: nobody will read it, and what an earlier Reel read is not known.
        for (const read of [true, false]) {
            const over = said(panel({ sent: [sent], read, over: true }))
            expect(over).toContain('No reply or reaction is known')
            expect(over).not.toContain('yet')
        }
        const long = said(panel({ sent: [sent], replies: 199, more: true }))
        expect(long).toContain('199+ replies')
        expect(long).not.toContain('the last at')
        expect(long).not.toContain('yet')
    })

    it('says why the channel is silent, and shows names as text', () => {
        const view = panel({ unread: 'you are not in this channel', unreadAt: '2026-12-27T11:00:00', ask: message({ channel: '<img src=x>', as: '<b>x</b>' }) })
        expect(said(view)).toContain('27 Dec, 11:00: you are not in this channel')
        expect(view.find('img').exists()).toBe(false)
        expect(said(view)).toContain('as <b>x</b>')
    })
})

describe('the token of Slack', () => {
    const bot = (over: Partial<Bot> = {}): Bot => ({ state: 'missing', saved: null, reason: '', ...over })
    const section = (over: Partial<Bot> = {}) => mount(SlackToken, { props: { slack: bot(over) } })

    it('is cleared as it is sent, and stands nowhere on the page', async () => {
        const view = section()
        const field = view.find('input[type="password"]')
        await field.setValue('typed-by-hand')
        await view.find('form').trigger('submit')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/machine/slack/token', { password: 'typed-by-hand' }]])
        expect((field.element as HTMLInputElement).value).toBe('')
        expect(view.html()).not.toContain('typed-by-hand')
    })

    it('leads to a new app with the rights named beside it', () => {
        const text = section().text()
        const asked = new URL(slackApp)
        expect(asked.origin + asked.pathname).toBe('https://api.slack.com/apps')
        for (const scope of slackScopes) {
            expect(text).toContain(scope)
            expect(asked.searchParams.get('manifest_yaml')).toContain('      - ' + scope + '\n')
        }
    })

    it('says that the channel is looked through, before a token is given and after', () => {
        for (const view of [section(), section({ state: 'saved', saved: '2026-12-27T10:00:00' })]) {
            expect(view.text()).toContain('Reel also looks through the channel each project names for messages that name you, and keeps their links to pull requests, never their text')
        }
    })

    it('says that Remove leaves the token good in Slack, and why there is none in next', async () => {
        const view = section({ state: 'saved', saved: '2026-12-27T10:00:00' })
        expect(view.text()).toContain('takes it off this Mac only')
        expect(view.find('input').exists()).toBe(false)
        await button(view, 'Replace').trigger('click')
        expect(view.find('input').exists()).toBe(true)
        const next = section({ state: 'unknown', reason: 'Next sends no messages.' })
        expect(next.html()).toContain('Next sends no messages.')
        expect(next.find('input').exists()).toBe(false)
    })
})
