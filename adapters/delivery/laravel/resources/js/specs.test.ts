import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref, type Ref } from 'vue'
import answered from './specs.fixture.json?raw'
import type { Read } from './specs'
import Specs from './pages/Specs.vue'
import type { Forge } from './types'

const server = vi.hoisted(() => ({ ask: vi.fn(), connection: undefined as unknown as Ref<string> }))
vi.mock('./socket', () => ({ frameProps: ['now'], useLive: () => server.connection }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask }))
enableAutoUnmount(afterEach)

// The handler's own answer: a Go test holds the file to it.
const fixture = () => JSON.parse(answered) as Read
let answer: Read
beforeEach(() => {
    answer = fixture()
    server.connection = ref('live')
    server.ask.mockReset().mockImplementation(async () => structuredClone(answer))
    vi.useRealTimers()
})

const frame = {
    projects: [], project: { id: 'p', name: 'shop', path: '/shop' }, autopilot: { position: 'free' as const, suspended: '', reach: 'merge' as const },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-25T09:05:00Z',
}
const layout = { template: '<div><slot name="title" /><slot /></div>' }
async function show(forge?: Forge) {
    const page = mount(Specs, { props: { ...frame, forge }, attachTo: document.body, global: { stubs: { AppLayout: layout } } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const item = (page: Page, title: string) => page.findAll('.item').find((i) => i.find('b').text() === title)!
const asked = () => server.ask.mock.calls.map((c) => c[0] as string)

describe('the specs page', () => {
    it('opens the first readable spec with its counts, its items and what is next', async () => {
        const page = await show()
        await page.findAll('.know-item').find((b) => b.find('b').text() === 'reel')!.trigger('click')
        expect(page.find('.spec-head h2').text()).toBe('Reel — a tool')
        expect(page.find('.spec-line').text()).toBe('3 of 7 done2 filed1 not filed1 fog1 merged, not checked')
        expect(item(page, 'Merged thing').find('.status').text()).toBe('Merged, not checked')
        expect(item(page, 'Going thing').find('.status').text()).toBe('Under way')
        expect(item(page, 'Filed thing').find('.why').text()).toBe('Wave 2 of the plan opens after wave 1. After Going thing.')
        expect(item(page, 'Free thing').find('.why').text()).toBe('Nothing holds it. Wave 1 is open.')
        expect(item(page, 'Far thing').find('.why').text()).toBe('Not clear enough to be a task yet.')
        expect(page.find('.spec-body').text()).toContain('Next in the plan: Free thing. Its wave is open.')
        expect(page.find('.spec-body').text()).toContain('Wave 3 entry “ghost” names no item.')
        // No button here changes the map.
        expect(page.text()).not.toMatch(/File a task|Check it|Send changes/)
    })

    it('folds done items away until asked, and shuts a phase that only waits to be read', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Done thing')).toBeUndefined()
        await button(page, 'Show 1 done item').trigger('click')
        expect(item(page, 'Done thing').find('.status').text()).toBe('Done')
        expect(item(page, 'Old thing')).toBeUndefined()
        await page.findAll('.phase-head')[0]!.trigger('click')
        expect(item(page, 'Old thing').find('.status').text()).toBe('Done')
    })

    it('draws the text of a spec and of an item as text, never as markup', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Merged thing').find('.goal').text()).toBe('goal <script>x</script>')
        expect(page.find('.spec-head p').text()).toBe('Does <b>things</b>.')
        await button(page, 'Specification').trigger('click')
        expect(page.find('.spec-text').element.textContent).toBe(answer.specs[2]!.text)
        expect(document.querySelector('.specs script, .specs b b')).toBeNull()
    })

    it('says why one spec cannot be read and shows the others, and that an epic holds the progress', async () => {
        const page = await show()
        await page.findAll('.know-item')[0]!.trigger('click')
        expect(page.find('.spec-body').text()).toContain('broken cannot be shown')
        expect(page.find('.spec-body').text()).toContain('No roadmap.md.')
        await button(page, 'Read spec.md').trigger('click')
        expect(page.find('.spec-text').element.textContent).toBe('# B\n')
        await page.findAll('.know-item')[1]!.trigger('click')
        expect(page.find('.spec-body').text()).toContain('Progress is on the epic.')
        expect(page.find('.spec-body .meter, .phase-head').exists()).toBe(false)
    })

    it('says there are none, and that there are no waves', async () => {
        answer = { ...answer, specs: [] }
        expect((await show()).text()).toContain('No specifications yet')
        answer = fixture()
        answer.specs[2]!.hasWaves = false
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(page.text()).toContain('This roadmap has no waves.')
    })

    it('names the forge in its own words and keeps the newer reading when it is silent', async () => {
        const gitlab: Forge = { service: 'GitLab', request: 'merge request', tool: 'glab' }
        const page = await show(gitlab)
        answer = { ...answer, stale: true, why: 'no network', commit: 'c'.repeat(40) }
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(page.text()).toContain('GitLab did not answer. The page is as it was read before.')
        expect(page.text()).not.toContain('GitHub')
        expect(page.text()).toContain('commit abababa')
        await button(page, 'Try again').trigger('click')
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/specs/documents')
    })

    it('takes the news of the tasks from a reading the forge was silent for', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        answer = { ...answer, stale: true, why: 'no network' }
        answer.specs[2]!.phases.flatMap((p) => p.items).find((i) => i.title === 'Going thing')!.paused = true
        await button(page, 'Roadmap').trigger('click')
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(item(page, 'Going thing').find('.status').text()).toBe('Paused')
        expect(page.text()).toContain('GitHub did not answer. The page is as it was read before.')
    })

    it('tells a finished run that is not merged and a state nobody can read from work to start', async () => {
        const items = answer.specs[2]!.phases.flatMap((p) => p.items)
        Object.assign(items.find((i) => i.title === 'Going thing')!, { run: 'completed', next: 'running' })
        Object.assign(items.find((i) => i.title === 'Filed thing')!, { status: '', next: 'running', unreadable: 'its state cannot be read: a/state: permission denied' })
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Going thing').find('.status').text()).toBe('Not merged yet')
        expect(item(page, 'Going thing').find('.why').text()).toContain('Its run in Reel is over. Its work is not merged yet.')
        expect(item(page, 'Filed thing').find('.status').text()).toBe('Cannot be read')
        expect(item(page, 'Filed thing').find('.why').text()).toContain('Its state cannot be read: a/state: permission denied.')
    })

    it('reads the tasks again at a live message and at the focus, and the main branch after a while', async () => {
        vi.useFakeTimers()
        const page = await show()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        window.dispatchEvent(new Event('focus'))
        vi.advanceTimersByTime(31_000)
        window.dispatchEvent(new Event('focus'))
        await flushPromises()
        const at = '/projects/p/specs/documents'
        expect(asked()).toEqual([at, at + '?live=1', at + '?live=1', at])
    })

    it('takes a full reading that a live message comes in the middle of, and keeps its failure', async () => {
        const page = await show()
        let answers: (read: Read) => void = () => {}
        server.ask.mockImplementationOnce(() => new Promise<Read>((done) => (answers = done)))
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await nextTick()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        answers({ ...answer, error: 'The default branch cannot be had.' })
        await flushPromises()
        await page.setProps({ now: '2026-12-25T09:05:02Z' })
        await flushPromises()
        expect(page.text()).toContain('The default branch cannot be had.')
    })

    it('asks git and the forge for nothing at a live message while nothing could be read', async () => {
        answer = { ...answer, error: 'The default branch cannot be had.' }
        const page = await show()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        expect(asked()).toEqual(['/projects/p/specs/documents'])
    })
})
