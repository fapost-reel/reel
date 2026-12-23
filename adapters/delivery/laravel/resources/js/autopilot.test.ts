import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import TopBar from './components/TopBar.vue'
import type { Frame } from './types'

vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

const frame = (reach: Frame['autopilot']['reach']): Frame => ({
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-23T12:00:00Z',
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
