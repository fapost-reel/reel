import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import HomeTools from './components/HomeTools.vue'

const answers = vi.hoisted(() => ({ ask: vi.fn() }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: answers.ask }))
vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn(), visit: vi.fn() } }))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    answers.ask.mockReset()
})

const node = { name: 'nvm', program: 'Node', folder: '~/.nvm/versions/node', versions: ['v22.2.0', 'v20.12.2'], chosen: '', problem: '' }
const shown = async (managers: unknown, error = '') => {
    answers.ask.mockResolvedValue({ managers, error })
    const page = mount(HomeTools, { props: { address: '/projects/p' } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof shown>>
const value = (page: Page) => page.find('#home-nvm').text()
/** Opens the list of a Dropdown and gives its rows. */
async function rows(page: Page, field: string) {
    await page.find(field).trigger('click')
    return new DOMWrapper(page.find(field).element.parentElement!).findAll('[role="option"]')
}
const choose = async (page: Page, field: string, name: string) => (await rows(page, field)).find((o) => o.text() === name)!.trigger('click')

describe('the tools of the home folder', () => {
    it('are not allowed until a person chooses one', async () => {
        const page = await shown([node])
        expect(value(page)).toBe('Not allowed')
        expect((await rows(page, '#home-nvm')).map((o) => o.text())).toEqual(['Not allowed', 'v22.2.0', 'v20.12.2'])
        await page.find('#home-nvm').trigger('click')
        await choose(page, '#home-nvm', 'v20.12.2')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/settings/home_tools', { manager: 'nvm', version: 'v20.12.2' }]])
    })

    it('return to what holds when a choice is refused, with the reason', async () => {
        const page = await shown([node])
        await choose(page, '#home-nvm', 'v20.12.2')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ action: 'Nothing was done. It is gone.' })
        options.onFinish!({} as never)
        await flushPromises()
        expect(value(page)).toBe('Not allowed')
        expect(page.find('[role="alert"]').text()).toContain('It is gone')
    })

    it('say that a chosen version is gone, which can still be taken back', async () => {
        const page = await shown([{ ...node, chosen: 'v18.0.0' }])
        expect(value(page)).toBe('v18.0.0, not there now')
        expect(page.text()).toContain('v18.0.0, not there now')
        expect(page.text()).toContain('Reel starts no run')
        // It is still the one chosen, and "Not allowed" takes it back.
        expect((await rows(page, '#home-nvm')).find((o) => o.attributes('aria-selected') === 'true')!.text()).toBe('v18.0.0, not there now')
        await page.find('#home-nvm').trigger('click')
        await choose(page, '#home-nvm', 'Not allowed')
        expect(vi.mocked(router.post).mock.lastCall!.slice(0, 2)).toEqual(['/projects/p/settings/home_tools', { manager: 'nvm', version: '' }])
    })

    it('say why a manager gives none, and that none was found', async () => {
        expect((await shown([{ ...node, versions: [], problem: '~/.nvm/versions/node cannot be used: .nvm is a link, which Reel does not follow' }])).text()).toContain('is a link')
        expect((await shown([])).text()).toContain('None found')
    })

    it('offer a PHP of Herd, which is one program, and name Herd where nothing is found', async () => {
        const herd = { name: 'herd', program: 'PHP', folder: '~/Library/Application Support/Herd/bin', versions: ['php84', 'php83'], chosen: '', problem: '' }
        const page = await shown([herd])
        expect((await rows(page, '#home-herd')).map((o) => o.text())).toEqual(['Not allowed', 'php84', 'php83'])
        await page.find('#home-herd').trigger('click')
        expect(page.text()).toContain('From herd, in ~/Library/Application Support/Herd/bin')
        expect(page.text()).toContain('that one program and nothing beside it')
        await choose(page, '#home-herd', 'php84')
        expect(vi.mocked(router.post).mock.lastCall!.slice(0, 2)).toEqual(['/projects/p/settings/home_tools', { manager: 'herd', version: 'php84' }])
        expect((await shown([])).text()).toContain('PHP with Laravel Herd')
    })

    it('do not pass for none when they cannot be read', async () => {
        for (const page of [await shown(undefined), await shown([], 'This Reel runs nothing.')]) {
            expect(page.find('[role="alert"]').exists()).toBe(true)
            expect(page.text()).not.toContain('None found')
            expect(page.find('[role="combobox"]').exists()).toBe(false)
        }
    })
})
