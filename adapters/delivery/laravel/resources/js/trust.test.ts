import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import TrustAsk from './components/TrustAsk.vue'
import TrustBar from './components/TrustBar.vue'
import TrustSettings from './components/TrustSettings.vue'
import type { Look } from './connect'
import Connect from './pages/Connect.vue'
import type { Trust } from './types'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn(), visit: vi.fn(), reload: vi.fn() }, usePage: () => ({ url: '/' }),
}))
vi.mock('./socket', () => ({ frameProps: [], reload: vi.fn(), useLive: () => ref('live') }))
vi.mock('./switching', () => ({ short: (c: string) => c, useSwitching: () => ({ switching: ref(null), busy: ref(false), refusal: ref(''), press: vi.fn() }) }))
enableAutoUnmount(afterEach)

const asked: { path: string; body: unknown }[] = []
let look: Partial<Look>
beforeEach(() => {
    asked.length = 0
    look = {
        state: 'trust', trust: '', address: 'https://example.invalid/their/repo', error: '', path: '/work/their', name: 'their',
        project: '', add: true, noted: false, noRepository: false, plan: null, branch: null, unpushed: [], barred: '', moved: false,
    }
    vi.stubGlobal('fetch', vi.fn(async (path: string, init?: { body?: string }) => {
        asked.push({ path, body: init?.body && JSON.parse(init.body) })
        const got = path.startsWith('/trust') ? { error: '' } : look
        return new Response(JSON.stringify(got), { headers: { 'Content-Type': 'application/json' } })
    }))
})

const project = (trust: Trust) => ({ id: 'p1', name: 'their', path: '/work/their', trust })

describe('the question about trust', () => {
    it('chooses nothing for the person and says what a yes lets Reel do', () => {
        const ask = mount(TrustAsk, { props: { path: '/work/their', address: 'https://example.invalid/their/repo', trust: '' } })
        const answers = ask.findAll('button')
        expect(answers.map((b) => b.text())).toEqual(['Yes, I trust it', 'No'])
        for (const b of answers) {
            expect(b.classes()).toEqual(['btn'])
            expect(b.attributes('aria-pressed')).toBeUndefined()
            expect(b.attributes('autofocus')).toBeUndefined()
        }
        expect(ask.text()).toContain("Reel will run this project's scripts and follow its instructions.")
        expect(ask.text()).toContain('Waits for your answer')
        expect(ask.text()).toContain('/work/their')
        // The address is text, not a link.
        expect(ask.text()).toContain('https://example.invalid/their/repo')
        expect(ask.find('a').exists()).toBe(false)
    })

    it('tells an address that could not be read from none', () => {
        const said = (address?: string | null) => mount(TrustAsk, { props: { path: '/work/their', trust: '', address } }).text()
        expect(said('')).toContain('No origin')
        for (const unread of [null, undefined]) {
            expect(said(unread)).toContain('no data: Reel cannot tell which address git uses')
            expect(said(unread)).not.toContain('No origin')
        }
    })

    it('offers to take back a connection that waits, before any answer', async () => {
        look.branch = { on: 'main', commit: 'c1', files: 1, since: '', bare: false, board: false } as unknown as Look['branch']
        const page = mount(Connect, { props: { path: '/work/their' }, global: { stubs: { ConnectTakeBack: { template: '<p>taking back</p>' } } } })
        await flushPromises()
        await page.findAll('button').find((b) => b.text() === 'Take it back')!.trigger('click')
        expect(page.text()).toContain('taking back')
        expect(page.text()).toContain('Do you trust this project?')
    })

    it('stands alone on the connect page until the yes, which the person gives', async () => {
        const page = mount(Connect, { props: { path: '/work/their' } })
        await flushPromises()
        expect(page.text()).toContain('Do you trust this project?')
        expect(page.text()).not.toContain('Add without changing it')
        await page.findAll('button').find((b) => b.text() === 'Yes, I trust it')!.trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/trust')!.body).toEqual({ project: '', path: '/work/their', yes: true })
    })

    it('says why nothing starts and leads to the answer', () => {
        for (const [trust, words] of [['', 'Waits for your answer'], ['no', 'Not trusted']] as const) {
            const bar = mount(TrustBar, { props: { project: project(trust) } })
            expect(bar.text()).toContain(words)
            expect(bar.text()).toContain('Nothing starts in this project')
            expect(bar.find('a').attributes('href')).toBe('/projects/p1/settings#trust')
        }
        expect(mount(TrustBar, { props: { project: project('yes') } }).find('a').exists()).toBe(false)
    })

    it('is changed in the settings', async () => {
        const row = mount(TrustSettings, { props: { project: project('yes') } })
        await row.findAll('button').find((b) => b.text() === 'Stop trusting')!.trigger('click')
        await flushPromises()
        expect(asked[0]!.body).toEqual({ project: 'p1', yes: false })
    })
})
