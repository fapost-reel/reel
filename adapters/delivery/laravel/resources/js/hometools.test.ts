import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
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
const value = (page: Awaited<ReturnType<typeof shown>>) => (page.find('#home-nvm').element as HTMLSelectElement).value

describe('the tools of the home folder', () => {
    it('are not allowed until a person chooses one', async () => {
        const page = await shown([node])
        expect(value(page)).toBe('')
        expect(page.findAll('option').map((o) => o.text())).toEqual(['Not allowed', 'v22.2.0', 'v20.12.2'])
        await page.find('#home-nvm').setValue('v20.12.2')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/settings/home_tools', { manager: 'nvm', version: 'v20.12.2' }]])
    })

    it('return to what holds when a choice is refused, with the reason', async () => {
        const page = await shown([node])
        await page.find('#home-nvm').setValue('v20.12.2')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ action: 'Nothing was done. It is gone.' })
        options.onFinish!({} as never)
        await flushPromises()
        expect(value(page)).toBe('')
        expect(page.find('[role="alert"]').text()).toContain('It is gone')
    })

    it('say that a chosen version is gone, which can still be taken back', async () => {
        const page = await shown([{ ...node, chosen: 'v18.0.0' }])
        expect(value(page)).toBe('v18.0.0')
        expect(page.text()).toContain('v18.0.0, not there now')
        expect(page.text()).toContain('Reel starts no run')
    })

    it('say why a manager gives none, and that none was found', async () => {
        expect((await shown([{ ...node, versions: [], problem: '~/.nvm/versions/node cannot be used: .nvm is a link, which Reel does not follow' }])).text()).toContain('is a link')
        expect((await shown([])).text()).toContain('None found')
    })

    it('offer a PHP of Herd, which is one program, and name Herd where nothing is found', async () => {
        const herd = { name: 'herd', program: 'PHP', folder: '~/Library/Application Support/Herd/bin', versions: ['php84', 'php83'], chosen: '', problem: '' }
        const page = await shown([herd])
        expect(page.findAll('option').map((o) => o.text())).toEqual(['Not allowed', 'php84', 'php83'])
        expect(page.text()).toContain('From herd, in ~/Library/Application Support/Herd/bin')
        expect(page.text()).toContain('that one program and nothing beside it')
        await page.find('#home-herd').setValue('php84')
        expect(vi.mocked(router.post).mock.lastCall!.slice(0, 2)).toEqual(['/projects/p/settings/home_tools', { manager: 'herd', version: 'php84' }])
        expect((await shown([])).text()).toContain('PHP with Laravel Herd')
    })

    it('do not pass for none when they cannot be read', async () => {
        for (const page of [await shown(undefined), await shown([], 'This Reel runs nothing.')]) {
            expect(page.find('[role="alert"]').exists()).toBe(true)
            expect(page.text()).not.toContain('None found')
            expect(page.find('select').exists()).toBe(false)
        }
    })
})
