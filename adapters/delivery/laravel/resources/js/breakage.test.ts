import { enableAutoUnmount, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Dock from './components/Dock.vue'
import NewTask from './pages/NewTask.vue'
import Project from './pages/Project.vue'
import type { Frame, Routes, Waiting } from './types'

const live = vi.hoisted(() => ({ request: (_: 'run' | 'frame'): { only?: string[] } => ({}) }))
vi.mock('./socket', () => ({
    frameProps: ['runs'],
    choose: vi.fn(),
    useLive: (page: { request: typeof live.request }) => ((live.request = page.request), ref('live')),
}))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn(), reload: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
afterEach(() => {
    sessionStorage.clear()
    vi.mocked(router.post).mockReset()
})

const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'pull_request' },
    runs: [], now: '2026-01-01T12:00:00Z',
}
const red: Waiting = { need: 'verification', reason: '', stage: 'verify', node: 'n1', stop: 7, stillRuns: false, raised: '', higher: false, questions: [], error: '', fresh: 'offered' }
const dock = (more: Partial<Waiting>) => mount(Dock, { props: { waiting: { ...red, ...more }, runClass: 'T2', busy: false, address: '/projects/p/runs/r1' } })
const buttons = (page: ReturnType<typeof dock>) => page.findAll('.actions button').map((b) => (b.classes('primary') ? '*' : '') + b.text())
const link = (page: ReturnType<typeof dock>, text: string) => page.findAll('a').find((a) => a.text() === text)?.attributes('href')
const file = 'File a task for this breakage'
const another = 'File another task'
const usual = ['*Send back to implement', 'Continue on fresh main', 'Verify again', 'Cancel the run']

describe('a run held by a red check', () => {
    it('files the task of the breakage, then says which task it waits for', () => {
        const none = dock({ breakage: null })
        expect(link(none, file)).toBe('/projects/p/tasks/new?breakage=r1')
        expect(none.find('a.primary').exists()).toBe(false)
        expect(link(dock({ fresh: '' }), file)).toBeUndefined()

        const queued = dock({ breakage: { task: 'mend', run: '', merged: false, open: false, earlier: false } })
        expect(queued.text()).toContain('Waits for mend')
        expect(link(queued, another)).toBeDefined()
        expect(buttons(queued)).toEqual(usual)

        const running = dock({ breakage: { task: 'mend', run: 'r2', merged: false, open: true, earlier: false } })
        expect(link(running, another)).toBeUndefined()
        expect(link(running, 'mend')).toBe('/projects/p/runs/r2')

        const ended = dock({ breakage: { task: 'mend', run: 'r2', merged: false, open: false, earlier: false } })
        expect(ended.text()).toContain('Waits for mend')
        expect(link(ended, another)).toBeDefined()

        const merged = dock({ fresh: 'old', breakage: { task: 'mend', run: 'r2', merged: true, open: false, earlier: false } })
        expect(merged.text()).toContain('mend is merged: continue on fresh main')
        expect(merged.text()).not.toContain('Once the default branch is mended')
        expect(link(merged, another)).toBeUndefined()
        const after = dock({ breakage: { task: 'mend', run: 'r2', merged: true, open: false, earlier: false }, unproven: [{ what: 'the page', why: 'no browser' }] })
        expect(buttons(after).filter((b) => b.startsWith('*'))).toEqual(['*Continue on fresh main'])

        // Another verification of the run may be red for another reason.
        const later = dock({ breakage: { task: 'mend', run: 'r2', merged: true, open: false, earlier: true } })
        expect(buttons(later)).toEqual(usual)
        expect(link(later, another)).toBeDefined()
    })

    // The button may come first for a reason of its own, and that is what the page says then.
    for (const [fresh, why] of [['old', 'These checks are red without your change too.'], ['author', 'The author found nothing to repair.']] as const) {
        it(`gives no advice for a task named at an earlier verification, where the checks are ${fresh === 'old' ? 'red without the change' : 'for nobody to repair'}`, () => {
            const page = dock({ fresh, breakage: { task: 'mend', run: 'r2', merged: true, open: false, earlier: true } })
            expect(page.text()).toContain('mend is merged.')
            expect(page.text()).not.toContain('mend is merged: continue')
            expect(page.text()).toContain(why)
            expect(buttons(page)[0]).toBe('*Continue on fresh main')
        })
    }

    it('asks what it waits for again when another run of the project moves', () => {
        const page = (waiting: Waiting) => mount(Project, { props: { ...frame, run: null, node: null, journal: { run: '', events: [], older: false, cursor: 0, before: 0, replaced: false }, waiting } })
        page(red)
        expect(live.request('frame').only).toEqual(['runs'])
        page({ ...red, breakage: { task: 'mend', run: 'r2', merged: false, open: true, earlier: false } })
        expect(live.request('frame').only).toEqual(['runs', 'waiting'])
    })
})

describe('the form of a breakage', () => {
    const routes: Routes = { error: '', classes: [] }
    const form = { run: 'r1', node: 'n1', stop: 7, id: 'mend-the-red-check-1', title: 'Mend the red check go: tests (go test)', goal: 'Checks are red.', depth: 'hotfix', priority: 0, mending: '', merged: false }
    const show = (breakage: typeof form | null) =>
        mount(NewTask, { props: { ...frame, runs: [{ id: 'r1', task: 'other', inCheckout: true, status: 'waiting', strip: [] }] as never, routes, queued: null, startable: '', breakage } })
    const title = (page: ReturnType<typeof show>) => page.find<HTMLInputElement>('[name="title"]').element.value

    it('is filled in a draft of its own, and the task names the run that waits', async () => {
        const own = show(null)
        await own.find('[name="title"]').setValue('My half-written task')
        own.unmount()

        const page = show(form)
        expect(title(page)).toBe(form.title)
        expect(page.text()).not.toContain('works in the checkout')
        await page.findAll('button').find((b) => b.text() === 'Add to queue')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![1]).toMatchObject({ breakage: 'r1', node: 'n1', stop: 7, depth: 'hotfix', priority: 0, goal: form.goal })
        page.unmount()

        // The same run held by another verification is filled in anew.
        const again = show(form)
        await again.find('[name="title"]').setValue('Edited')
        again.unmount()
        const later = show({ ...form, node: 'n2', title: 'Mend the red check go: vet' })
        expect(title(later)).toBe('Mend the red check go: vet')
        later.unmount()

        expect(title(show(null))).toBe('My half-written task')
    })

    it('sends back the task the run waited for when it was filled in, and whether that was merged', async () => {
        const sent = async (page: ReturnType<typeof show>) => {
            await page.findAll('button').find((b) => b.text() === 'Add to queue')!.trigger('click')
            page.unmount()
            return vi.mocked(router.post).mock.lastCall![1] as unknown as Record<string, unknown>
        }
        const first = show(form)
        await first.find('[name="goal"]').setValue('Edited')
        expect(await sent(first)).toMatchObject({ mending: '', merged: false })
        // The run has a task by now: what was kept of the older form would send its taken id again.
        const next = show({ ...form, id: 'mend-the-red-check-2', mending: 'mend-the-red-check-1' })
        expect(title(next)).toBe(form.title)
        expect(next.find<HTMLTextAreaElement>('[name="goal"]').element.value).toBe(form.goal)
        await next.find('[name="goal"]').setValue('Second words')
        expect(await sent(next)).toMatchObject({ id: 'mend-the-red-check-2', mending: 'mend-the-red-check-1', merged: false })
        // The same task, merged meanwhile: the words stay, and the fresh form says that it is merged.
        const merged = show({ ...form, id: 'mend-the-red-check-2', mending: 'mend-the-red-check-1', merged: true })
        expect(await sent(merged)).toMatchObject({ goal: 'Second words', mending: 'mend-the-red-check-1', merged: true })
    })

    it('sends the id that is free now, and leaves one the person wrote', async () => {
        const sent = async (page: ReturnType<typeof show>) => {
            await page.findAll('button').find((b) => b.text() === 'Add to queue')!.trigger('click')
            page.unmount()
            return vi.mocked(router.post).mock.lastCall![1] as unknown as Record<string, unknown>
        }
        const first = show(form)
        await first.find('[name="goal"]').setValue('Edited')
        expect(await sent(first)).toMatchObject({ id: 'mend-the-red-check-1' })
        // Another run held by the same check has taken it since.
        const next = show({ ...form, id: 'mend-the-red-check-2' })
        expect(await sent(next)).toMatchObject({ id: 'mend-the-red-check-2', goal: 'Edited' })

        const own = show({ ...form, id: 'mend-the-red-check-2' })
        await own.find('[name="id"]').setValue('my-own')
        own.unmount()
        expect(await sent(show({ ...form, id: 'mend-the-red-check-3' }))).toMatchObject({ id: 'my-own' })
    })
})
