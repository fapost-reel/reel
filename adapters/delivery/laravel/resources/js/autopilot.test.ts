import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import TopBar from './components/TopBar.vue'
import type { Frame } from './types'

vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

const frame = (reach: Frame['autopilot']['reach']): Frame => ({
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach },
    runs: [], now: '2026-12-23T12:00:00Z',
})
const show = (reach: Frame['autopilot']['reach']) => mount(TopBar, { props: { frame: frame(reach), connection: 'live', list: false } })

describe('the level of the project', () => {
    it('stands in the header in words that lead to the settings', () => {
        const link = show('merge').find('a[href="/projects/p/settings"]')
        expect(link.text()).toBe('up to Merge')
        expect(show('pull_request').find('a').text()).toBe('up to Pull request')
        expect(show('ask').find('a').text()).toBe('Show me first')
    })

    it('is not chosen in the header any more', () => {
        const page = show('merge')
        expect(page.find('select').exists()).toBe(false)
        expect(page.text()).not.toContain('Reel takes the work as far as')
    })
})

describe('an autopilot that waits', () => {
    const bar = (autopilot: Partial<Frame['autopilot']>) => {
        const f = frame('merge')
        return mount(TopBar, { props: { frame: { ...f, autopilot: { ...f.autopilot, position: 'free', ...autopilot } }, connection: 'live', list: false } })
    }
    const later = '2026-12-23T12:30:00Z'

    it('says why it is suspended and when Reel tries again', () => {
        expect(bar({ suspended: 'No login.', again: later }).text()).toMatch(/No login\. Reel tries again by itself at \d\d:30\./)
        expect(bar({ suspended: 'No login.', again: '2026-12-25T12:30:00Z' }).text()).toMatch(/itself at 2\d Dec, \d\d:30\./)
        expect(bar({ suspended: 'No login.', again: '2026-12-23T11:00:00Z' }).text()).toContain('by itself now, or once the run under way ends.')
        expect(bar({ suspended: 'No login.', again: null }).text()).not.toContain('by itself')
    })

    it('says that it waits for the provider and can be told to try now', async () => {
        const page = bar({ waits: 'provider_limit', again: later })
        expect(page.text()).toContain("The provider's limit is reached.")
        expect(bar({ waits: 'network', again: later }).text()).toContain('cannot be reached.')
        await page.findAll('button').find((b) => b.text() === 'Try now')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![0]).toBe('/projects/p/autopilot/resume')
    })
})
