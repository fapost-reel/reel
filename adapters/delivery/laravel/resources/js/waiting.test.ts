import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Rail from './components/Rail.vue'
import { what, why } from './history'
import Proposals from './components/Proposals.vue'
import type { Intervention, Proposal } from './types'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/', props: {} }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    document.body.innerHTML = ''
})

const proposal = (id: number, kind: Proposal['kind'], more: Partial<Proposal> = {}): Proposal => ({
    id, kind, run: 'r1', task: 'a', reason: 'it is safer', client: 'Claude Code', madeAt: '2026-01-01T11:00:00Z', answers: [], position: '', ...more,
})
const show = (proposals: Proposal[]) => mount(Proposals, { props: { project: 'p', proposals }, attachTo: document.body })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])

describe('what agents ask a yes for', () => {
    it('is nothing where nothing is asked', () => {
        expect(show([]).find('section').exists()).toBe(false)
    })

    it('names what each does, takes one by its button and dismisses it by the other', async () => {
        const page = show([
            proposal(4, 'autopilot', { run: '', task: '', position: 'free' }),
            proposal(5, 'close_task', { run: '' }),
            proposal(6, 'cancel_run'),
        ])
        expect(page.find('h2').text()).toBe('Agents ask for your yes')
        await button(page, 'Turn the autopilot on — without stops').trigger('click')
        vi.mocked(router.post).mock.lastCall![2]!.onFinish!({} as never)
        await page.vm.$nextTick()
        expect(button(page, 'Take a out of the queue')).toBeTruthy()
        expect(button(page, 'Cancel the run of a').classes()).toContain('danger')
        await page.find('#proposal-5').findAll('button').find((b) => b.text() === 'Dismiss')!.trigger('click')
        expect(posted()).toEqual([['/projects/p/proposals/4/take', {}], ['/projects/p/proposals/5/decline', {}]])
    })

    it('never renders an agent’s words as markup', () => {
        const words = '<img src=x onerror=alert(1)>'
        const page = show([proposal(3, 'cancel_run', { reason: words, client: words })])
        expect(page.find('img').exists()).toBe(false)
        expect(page.text()).toContain(words)
    })
})

describe('the rail', () => {
    it('counts what waits in a section, and shows nothing for none', () => {
        const rail = (queue: number) => mount(Rail, { props: { href: '/projects/p', counts: { runs: 0, queue, specs: 0 } } })
        const entry = rail(3).find('a[aria-label="Queue: 3 wait for you"]')
        expect(entry.attributes('href')).toBe('/projects/p/queue')
        expect(entry.find('.rail-count').text()).toBe('3')
        expect(rail(0).find('.rail-count').exists()).toBe(false)
        expect(rail(0).find('a[aria-label="Queue"]').exists()).toBe(true)
    })
})

describe('a proposal in a run’s history', () => {
    const forge = { request: 'pull request' } as never
    const entry = (kind: string, by: string, reason: string): Intervention => ({ at: '', by, run: 'r1', stage: '', kind, choice: '', question: '', reason }) as unknown as Intervention

    it('is told in words', () => {
        expect(what(entry('proposal.made', 'agent', 'cancel_run: no need'), forge)).toBe('proposed to cancel the run')
        expect(why(entry('proposal.made', 'agent', 'cancel_run: no need'))).toBe('no need')
        expect(what(entry('proposal.taken', 'person', 'as proposed'), forge)).toBe('took the proposal')
        expect(what(entry('proposal.declined', 'person', ''), forge)).toBe('dismissed the proposal')
        expect(why(entry('proposal.declined', 'person', ''))).toBe('')
        expect(what(entry('proposal.refused', 'reel', 'gone'), forge)).toBe('refused the proposal')
        expect(what(entry('proposal.replaced', 'agent', '12'), forge)).toBe('replaced the proposal')
        expect(why(entry('proposal.replaced', 'agent', '12'))).toBe('')
    })
})
