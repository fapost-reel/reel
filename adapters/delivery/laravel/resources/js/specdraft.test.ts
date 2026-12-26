import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { ended, proposed } from './proposal'
import Waiting from './pages/Waiting.vue'
import type { Frame, Proposal, WaitingList } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/', props: {} }),
}))
enableAutoUnmount(afterEach)

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const draft: Proposal = {
    id: 4, kind: 'spec_edit', run: '', task: '', reason: 'agreed with you', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z',
    answers: [], position: '', state: 'open', why: '', outcome: '', by: '', settledAt: null,
    spec: { id: 'reel', commit: 'abcdef1234567', files: [{ path: '.ai/specs/reel/spec.md', before: '# Old\n', after: '# <b>New</b>\n' }] },
}
const list: WaitingList = {
    important: [], outdated: [], decided: [],
    rest: [{
        kind: 'proposal', run: '', task: '', class: '', need: '', reason: '', stage: '', node: '', stop: 0, at: draft.madeAt,
        questions: [], unreadable: '', asked: null, proposals: [draft],
    }],
}
const standing = { moved: [] as string[], already: false, blocked: '', stale: '', error: '' }

let answer: () => Promise<Response>
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    answer = () => Promise.resolve(new Response(JSON.stringify(standing)))
    vi.stubGlobal('fetch', vi.fn(() => answer()))
})

const show = () =>
    mount(Waiting, { props: { ...frame, list }, global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const send = (page: Page) => button(page, 'Send as one pull request')

describe('the draft of a specification', () => {
    it('shows the edit word for word, as text, with its base', async () => {
        const page = show()
        await flushPromises()
        const text = page.text()
        expect(text).toContain('.ai/specs/reel/spec.md')
        expect(text).toContain('abcdef1')
        expect(text).toContain('# Old')
        expect(text).toContain('# <b>New</b>')
        expect(page.find('b b').exists()).toBe(false)
        expect(vi.mocked(fetch).mock.calls[0]![0]).toBe('/projects/p/waiting/proposals/4/standing')
        await send(page).trigger('click')
        expect(vi.mocked(router.post).mock.calls[0]![0]).toBe('/projects/p/proposals/4/take')
    })

    it('says that it compares, and lets the press be made', () => {
        answer = () => new Promise(() => {})
        const page = show()
        expect(page.text()).toContain('Comparing with the default branch…')
        expect(send(page).attributes('disabled')).toBeUndefined()
    })

    it('says why it was not compared', async () => {
        for (const reply of [() => Promise.resolve(new Response(JSON.stringify({ ...standing, stale: 'the forge is silent' }))),
            () => Promise.resolve(new Response('no', { status: 500 }))]) {
            answer = reply
            const page = show()
            await flushPromises()
            expect(page.text()).toContain('Not compared: ')
            expect(page.text()).toContain('Reel compares again when you press.')
            expect(send(page).attributes('disabled')).toBeUndefined()
        }
    })

    it('offers no send for a moved draft, and lets it be dismissed', async () => {
        answer = () => Promise.resolve(new Response(JSON.stringify({ ...standing, moved: ['spec.md', 'roadmap.md'] })))
        const page = show()
        await flushPromises()
        expect(page.text()).toContain('Changed on the default branch since the draft: spec.md, roadmap.md. Ask the agent to draft it again.')
        expect(send(page).attributes('disabled')).toBeDefined()
        expect(button(page, 'Dismiss').attributes('disabled')).toBeUndefined()
    })

    it('says that it is on the default branch already, and what else holds it', async () => {
        answer = () => Promise.resolve(new Response(JSON.stringify({ ...standing, already: true, blocked: 'an open epic holds it' })))
        const page = show()
        await flushPromises()
        expect(page.text()).toContain('This edit is on the default branch already.')
        expect(page.text()).toContain('an open epic holds it')
        expect(send(page).attributes('disabled')).toBeDefined()
    })

    it('is named in the list of those decided', () => {
        expect(proposed(draft)).toBe('An edit of the specification reel')
        expect(ended({ ...draft, state: 'refused', outcome: 'Nothing was sent.' })).toBe('refused by Reel: Nothing was sent.')
    })
})
