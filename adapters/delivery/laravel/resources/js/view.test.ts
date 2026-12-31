import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { daemon } from './testterminal'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

beforeEach(() => {
    // A fresh view.ts for each case: it holds the choice.
    vi.resetModules()
    localStorage.clear()
})
afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
})

const load = () => import('./view')
const elsewhere = (key: string, newValue: string | null) => window.dispatchEvent(Object.assign(new Event('storage'), { key, newValue }))
const pressed = (buttons: { attributes(name: string): string | undefined }[]) => buttons.map((b) => b.attributes('aria-pressed'))

describe('the view of conversations', () => {
    it('is detailed until the person chooses, and is kept in this browser', async () => {
        const { short, setShort, startView } = await load()
        startView()
        expect(short.value).toBe(false)
        setShort(true)
        expect([short.value, localStorage.getItem('reel.terminal.view')]).toEqual([true, 'short'])
        setShort(false)
        expect([short.value, localStorage.getItem('reel.terminal.view')]).toEqual([false, 'detailed'])
    })

    it('is the kept one at the start, and follows another tab', async () => {
        localStorage.setItem('reel.terminal.view', 'short')
        const { short, startView } = await load()
        startView()
        expect(short.value).toBe(true)
        elsewhere('reel.terminal.view', 'detailed')
        expect(short.value).toBe(false)
        elsewhere('other', 'short')
        expect(short.value).toBe(false)
        elsewhere('reel.terminal.view', 'short')
        expect(short.value).toBe(true)
    })

    it('holds where nothing can be kept', async () => {
        const refuse = () => {
            throw new Error('refused')
        }
        vi.stubGlobal('localStorage', { getItem: refuse, setItem: refuse })
        const { short, setShort, startView } = await load()
        startView()
        setShort(true)
        expect(short.value).toBe(true)
    })
})

describe('the switch of the view', () => {
    async function mounted(shown?: boolean) {
        const view = await load()
        const { default: ViewSwitch } = await import('./components/ViewSwitch.vue')
        const page = mount(ViewSwitch, { props: shown === undefined ? {} : { shown } })
        return { view, page, buttons: () => page.findAll('button') }
    }

    it('says which view is chosen and changes it', async () => {
        const { view, page, buttons } = await mounted()
        expect(page.find('[role="group"]').attributes('aria-label')).toBeTruthy()
        expect(buttons().map((b) => b.text())).toEqual(['Detailed', 'Short'])
        expect(pressed(buttons())).toEqual(['true', 'false'])
        await buttons()[1].trigger('click')
        expect([view.short.value, pressed(buttons())]).toEqual([true, ['false', 'true']])
        // With no conversation shown there is nothing to say of one.
        expect(page.text()).not.toContain('next conversation')
    })

    it('says so when the conversation shown has the other view', async () => {
        const { page, buttons } = await mounted(false)
        expect(page.text()).not.toContain('next conversation')
        await buttons()[1].trigger('click')
        expect(page.text()).toContain('Acts from the next conversation.')
        await buttons()[0].trigger('click')
        expect(page.text()).not.toContain('next conversation')
    })

    it('is what a new conversation is asked for with', async () => {
        const view = await load()
        const { default: AgentDialog } = await import('./components/AgentDialog.vue')
        const { emptyDraft } = await import('./draft')
        view.setShort(true)
        const asked = daemon()
        const page = mount(AgentDialog, { props: { project: 'p', draft: emptyDraft(), unavailable: '' } })
        await page.find('button').trigger('click')
        await flushPromises()
        expect(JSON.parse(asked[0].init.body as string).short).toBe(true)
    })
})
