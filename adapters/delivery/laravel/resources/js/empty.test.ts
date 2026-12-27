import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Empty from './pages/Empty.vue'

const reload = vi.hoisted(() => vi.fn(async (_only: string[]) => true))
vi.mock('./socket', () => ({ reload }))
vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { post: vi.fn() } }))

beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ error: '', rows: [] }) })))
})
afterEach(() => vi.useRealTimers())

// There is no project yet, so no channel to listen on: the page has to ask.
describe('the page without projects', () => {
    it('asks again every few seconds, one request at a time, until it is left', async () => {
        const page = mount(Empty)
        expect(page.find('a[href="/connect"]').text()).toBe('Connect project')
        expect(page.text()).not.toContain('reel project')
        await vi.advanceTimersByTimeAsync(9000)
        expect(reload.mock.calls.length).toBe(3)
        page.unmount()
        await vi.advanceTimersByTimeAsync(30_000)
        expect(reload.mock.calls.length).toBe(3)
    })
})
