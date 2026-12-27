import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import WaitingList from './components/WaitingList.vue'
import type { WaitingList as List } from './types'

vi.mock('./socket', () => ({ frameProps: ['runs'], useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/', props: {} }),
}))
enableAutoUnmount(afterEach)

const list: List = {
    rest: [], outdated: [], decided: [],
    important: [{
        kind: 'gate', run: 'r2', task: 'big', class: 'T3', need: 'gate', reason: '', stage: '', node: 'n1', stop: 7, at: '2026-01-01T11:00:00Z',
        questions: [], unreadable: '', asked: null,
        proposals: [{
            id: 12, kind: 'cancel_run', run: 'r2', task: 'big', reason: 'the design is moot', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z',
            answers: [], position: '', state: 'open', why: '', outcome: '', by: '', settledAt: null,
        }],
    }],
}

describe('a proposal about a run at its gate', () => {
    it('stands under the design, to be taken or dismissed, and approves nothing', async () => {
        const page = mount(WaitingList, { props: { project: 'p', list } })
        expect(page.find('#proposal-12').text()).toContain('the design is moot')
        expect(page.findAll('button:not([aria-label])').map((b) => b.text())).toEqual(['Cancel run r2 of big', 'Dismiss'])
        await page.findAll('button:not([aria-label])')[0].trigger('click')
        await page.findAll('button').find((b) => b.text() === 'Cancel the run')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])).toEqual([['/projects/p/proposals/12/take', {}]])
    })
})
