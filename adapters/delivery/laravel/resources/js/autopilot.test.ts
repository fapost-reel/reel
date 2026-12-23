import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import TopBar from './components/TopBar.vue'
import type { Frame } from './types'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.mocked(router.post).mockReset())

const frame = (reach: Frame['autopilot']['reach']): Frame => ({
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-23T12:00:00Z',
})
const show = (reach: Frame['autopilot']['reach']) => mount(TopBar, { props: { frame: frame(reach), connection: 'live', list: false } })

describe('the level of the project', () => {
    it('is shown with what it means for the two kinds of run', () => {
        const page = show('merge')
        expect(page.text()).toContain('Reel takes the work as far as')
        expect(page.text()).toContain('The autopilot goes there by itself. A run you start asks before it sends and before it merges.')
        const select = page.find('select')
        expect(select.element.value).toBe('merge')
        expect(select.findAll('option').map((o) => o.text())).toEqual(['Show me first', 'Commit', 'Branch', 'Pull request', 'Merge'])
        expect(page.find('label').attributes('for')).toBe(select.attributes('id'))
        expect(page.text()).not.toContain('does not take tasks')
    })

    it('says nothing of a merge or a send where there is none', () => {
        expect(show('pull_request').text()).toContain('A run you start asks before it sends.')
        expect(show('pull_request').text()).not.toContain('merges')
        expect(show('commit').text()).toContain('Nothing leaves this machine.')
        expect(show('ask').text()).toContain('Every run shows what it would send and waits for your yes.')
    })

    it('is sent when a person picks another, and shows the old one when that is refused', async () => {
        const page = show('merge')
        const select = page.find('select')
        await select.setValue('pull_request')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/reach', { level: 'pull_request' }]])
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ autopilot: 'refused: no such level' })
        options.onFinish!({} as never)
        await page.vm.$nextTick()
        expect(select.element.value).toBe('merge')
        expect(page.find('[role="alert"]').text()).toContain('The level stayed Merge')
    })
})
