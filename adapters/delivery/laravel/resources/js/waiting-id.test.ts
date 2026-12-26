import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import CopyId from './components/CopyId.vue'
import Waiting from './pages/Waiting.vue'
import type { Frame, Proposal, WaitingItem, WaitingList } from './types'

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
const proposal = (id: number, task: string, more: Partial<Proposal> = {}): Proposal => ({
    id, kind: 'close_task', run: '', task, reason: 'r', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z', answers: [],
    position: '', state: 'open', why: '', outcome: '', by: '', settledAt: null, ...more,
})
const item = (kind: WaitingItem['kind'], task: string, proposals: Proposal[] = []): WaitingItem => ({
    kind, run: kind === 'proposal' ? '' : 'r-' + task, task, class: 'T1', need: 'stopped', reason: '', stage: '', node: 'n', stop: 1,
    at: '2026-01-01T11:00:00Z', questions: [], unreadable: '', asked: null, proposals,
})

describe('a task named on the list of what waits', () => {
    it('has a button that copies its id beside the name, on every row', () => {
        const list: WaitingList = {
            important: [item('gate', 'designed')],
            rest: [item('stop', 'stopped-one'), item('proposal', 'unneeded', [proposal(1, 'unneeded')]),
                item('proposal', '', [proposal(2, '', { kind: 'autopilot', position: 'free' })])],
            outdated: [proposal(3, 'stale', { why: 'gone' })],
            decided: [proposal(4, 'settled', { state: 'declined', by: 'you' })],
        }
        const page = mount(Waiting, { props: { ...frame, list }, global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } } })
        expect(page.findAllComponents(CopyId).map((c) => c.props('id'))).toEqual(['designed', 'stopped-one', 'unneeded', 'stale', 'settled'])
        expect(page.findAll('button .copy-id')).toHaveLength(0)
    })
})
