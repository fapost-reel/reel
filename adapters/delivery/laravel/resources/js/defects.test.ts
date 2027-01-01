import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Defects from './components/Defects.vue'
import NewTask from './pages/NewTask.vue'
import Project from './pages/Project.vue'
import { what, why } from './history'
import { forgeWords } from './forge'
import type { BreakageDraft, Defect, DefectDraft, Defects as Marks, Frame, Intervention, Routes, Run } from './types'

const live = vi.hoisted(() => ({ request: (_: 'run' | 'frame'): { only?: string[] } => ({}) }))
vi.mock('./socket', () => ({
    frameProps: ['runs'],
    choose: vi.fn(),
    reload: vi.fn(async () => true),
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

const at = '2026-01-01T12:00:00Z'
const mark = (more: Partial<Defect> = {}): Defect => ({ mark: 5, text: '500 on <b>login</b>', by: 'person', at, task: null, ...more })
const marks = (...list: Defect[]): Marks => ({ state: list.length ? 'marked' : 'not marked', marks: list, takenBack: [] })
const card = (defects: Marks) => mount(Defects, { attachTo: document.body, props: { defects, project: 'p', run: 'r1', busy: false } })
type Card = ReturnType<typeof card>
const button = (page: Card, name: string) => page.findAll('button').find((b) => b.text() === name)
const link = (page: Card, name: string) => page.findAll('a').find((a) => a.text() === name)?.attributes('href')
const field = (page: Card) => page.find<HTMLInputElement>('input')
const file = 'File a task to mend it'

describe('the defects of a merged run', () => {
    it('says that it is not marked, never that there are none', () => {
        const page = card(marks())
        expect(page.text()).toContain('Defects found after the merge')
        expect(page.text()).toContain('Not marked')
        expect(page.text()).toContain('nobody has said')
        expect(page.text().toLowerCase()).not.toMatch(/no defects|none found|nothing broke/)
        expect(page.find('.primary').exists()).toBe(false)
    })

    it('says after the only mark was taken back that none stands and where it is, never that nobody said so', () => {
        const page = card({ ...marks(), takenBack: [mark({ takenBackAt: at })] })
        expect(page.text()).toContain('no mark stands')
        expect(page.text()).toContain('taken back and is in the history')
        expect(page.text()).not.toContain('nobody has said')
        expect(page.text()).not.toContain('500 on')
    })

    it('parts one mark from another', () => {
        expect(card(marks(mark(), mark({ mark: 9, text: 'two' }))).findAll('.defect-mark')).toHaveLength(2)
    })

    it('shows each mark as words, and files a task only by a press of its own', () => {
        const page = card(marks(mark(), mark({ mark: 9, text: 'the list is empty' })))
        expect(page.text()).toContain('500 on <b>login</b>')
        expect(page.find('b b').exists()).toBe(false)
        expect(page.findAll('a').filter((a) => a.text() === file).map((a) => a.attributes('href'))).toEqual([
            '/projects/p/tasks/new?defect=r1&mark=5',
            '/projects/p/tasks/new?defect=r1&mark=9',
        ])
        expect(page.emitted()).toEqual({})
    })

    it('says which task mends a mark and how it stands', () => {
        const named = (run: string, open: boolean, merged: boolean) => card(marks(mark({ task: { task: 'mend', run, open, merged } })))
        const queued = named('', false, false)
        expect(queued.text()).toContain('mend')
        expect(queued.text()).toContain('no run yet')
        expect(link(queued, file)).toBeUndefined()
        expect(link(queued, 'File another task')).toBe('/projects/p/tasks/new?defect=r1&mark=5')
        const under = named('r2', true, false)
        expect(under.text()).toContain('under way')
        expect(link(under, 'mend')).toBe('/projects/p/runs/r2')
        expect(link(under, 'File another task')).toBeUndefined()
        const merged = named('r2', false, true)
        expect(merged.text()).toContain('merged')
        expect(link(merged, 'File another task')).toBeUndefined()
        const ended = named('r2', false, false)
        expect(ended.text()).toContain('not merged')
        expect(link(ended, 'File another task')).toBeDefined()
    })

    it('takes a mark back only after it is confirmed in place, by its number', async () => {
        const page = card(marks(mark(), mark({ mark: 9, text: 'two' })))
        await page.findAll('button').filter((b) => b.text() === 'Take the mark back')[1].trigger('click')
        expect(page.emitted('back')).toBeUndefined()
        await button(page, 'Keep it')!.trigger('click')
        await page.findAll('button').filter((b) => b.text() === 'Take the mark back')[1].trigger('click')
        await button(page, 'Take it back')!.trigger('click')
        expect(page.emitted('back')).toEqual([[{ mark: 9 }]])
    })

    it('keeps what was typed until the new mark appears', async () => {
        const page = card(marks())
        await button(page, 'Mark a defect')!.trigger('click')
        expect(field(page).attributes('maxlength')).toBe('1000')
        await field(page).setValue('  the list   is empty ')
        await page.find('form').trigger('submit')
        expect(page.emitted('mark')).toEqual([[{ why: 'the list   is empty' }]])
        // A refusal, or another window's mark, leaves the words.
        await page.setProps({ busy: true })
        await page.setProps({ busy: false, defects: marks(mark({ mark: 3, text: 'another' })) })
        expect(field(page).element.value).toBe('  the list   is empty ')
        await page.setProps({ defects: marks(mark({ mark: 3, text: 'another' }), mark({ mark: 4, text: 'the list is empty' })) })
        expect(field(page).exists()).toBe(false)
        await button(page, 'Mark a defect')!.trigger('click')
        expect(field(page).element.value).toBe('')
    })
})

const run = (more: Partial<Run> = {}): Run => ({
    id: 'r1', task: 'a', class: 'T1', mode: 'manual', status: 'completed', need: '', reason: '', evaluation: 'not_verified', acceptance: 'pending',
    createdAt: at, strip: [], asksMerge: false, baseCommit: 'abc', readAt: at,
    stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 },
    cancelling: false, left: '', reach: 'merge', mergeSince: null, allowed: false, asked: null, merge: null,
    judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '', ...more,
})
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], now: at,
}
const shown = (more: Partial<Run>) =>
    mount(Project, { props: { ...frame, run: run(more), node: null, waiting: null, journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false } } })

describe("a run's page", () => {
    it('has no defects for a run that is not merged, and marks a merged one on its own address', async () => {
        expect(shown({ defects: null }).findComponent(Defects).exists()).toBe(false)
        const page = shown({ defects: marks() })
        page.findComponent(Defects).vm.$emit('mark', { why: 'it broke' })
        expect(vi.mocked(router.post).mock.lastCall!.slice(0, 2)).toEqual(['/projects/p/runs/r1/defect', { why: 'it broke' }])
    })

    it('asks for the run again while a mark has a task', () => {
        shown({ defects: marks(mark()) })
        expect(live.request('frame').only).toEqual(['runs'])
        shown({ defects: marks(mark({ task: { task: 'mend', run: '', open: false, merged: false } })) })
        expect(live.request('frame').only).toEqual(['runs', 'run'])
    })
})

describe('the history of a mark', () => {
    it('reads as what was done', () => {
        const entry = (more: Partial<Intervention>): Intervention => ({ at, by: 'person', stage: '', kind: 'defect', question: '', choice: 'marked', reason: 'it broke', for: '', ...more })
        const forge = forgeWords()
        expect(what(entry({}), forge)).toBe('marked a defect')
        expect(what(entry({ choice: 'taken_back' }), forge)).toBe('took back the mark of a defect')
        expect(what(entry({ kind: 'defect_task', choice: 'mend' }), forge)).toBe('filed mend to mend a defect')
        expect(why(entry({}))).toBe('it broke')
    })
})

const routes: Routes = { error: '', classes: [] }
const defect: DefectDraft = { run: 'r1', mark: 5, title: 'Mend what a broke: 500', goal: 'Mend it.', id: 'mend-a-1', mending: '' }
const breakage: BreakageDraft = { run: 'r1', node: 'n1', stop: 7, id: 'mend-the-red-check-1', title: 'Mend the red check', goal: 'Checks are red.', depth: 'hotfix', priority: 0, mending: '', merged: false }

describe('the form of a defect', () => {
    const show = (more: { defect?: DefectDraft | null; breakage?: BreakageDraft | null } = {}) =>
        mount(NewTask, { props: { ...frame, runs: [], routes, queued: null, startable: '', ...more } })
    type Form = ReturnType<typeof show>
    const title = (page: Form) => page.find<HTMLInputElement>('[name="title"]').element.value
    const add = async (page: Form) => {
        await page.findAll('button').find((b) => b.text() === 'Add to queue')!.trigger('click')
        return vi.mocked(router.post).mock.lastCall![1] as unknown as Record<string, unknown>
    }
    const answer = async (how: 'onSuccess' | 'onError', errors?: Record<string, string>) => {
        const options = vi.mocked(router.post).mock.lastCall![2] as Record<string, (e?: unknown) => void>
        options[how](errors)
        options.onFinish()
        await flushPromises()
    }

    it('is filled in once, kept under a draft of its own, and names the run and the mark', async () => {
        const own = show()
        await own.find('[name="title"]').setValue('My half-written task')
        own.unmount()
        const page = show({ defect })
        expect(title(page)).toBe(defect.title)
        const sent = await add(page)
        expect(sent).toMatchObject({ defect: 'r1', mark: 5, goal: 'Mend it.', depth: '', priority: 4 })
        expect(sent).not.toHaveProperty('breakage')
        page.unmount()
        const other = show({ defect: { ...defect, mark: 9, title: 'Another' } })
        expect(title(other)).toBe('Another')
        other.unmount()
        expect(title(show())).toBe('My half-written task')
    })

    it('puts the suggested id into the form and sends back the task the mark had', async () => {
        const first = show({ defect })
        expect(await add(first)).toMatchObject({ id: 'mend-a-1', mending: '' })
        await first.find('[name="title"]').setValue('Edited')
        first.unmount()
        // The mark has a task by now: what was kept of the older form would send its taken id again.
        const next = show({ defect: { ...defect, id: 'mend-a-2', mending: 'mend-a-1' } })
        expect(title(next)).toBe(defect.title)
        expect(await add(next)).toMatchObject({ id: 'mend-a-2', mending: 'mend-a-1' })
    })

    it('puts the id that is free now into a draft kept with an older suggestion, and leaves the words', async () => {
        const first = show({ defect })
        await first.find('[name="title"]').setValue('Edited')
        first.unmount()
        // A task of another mark of the run has taken the id since.
        const next = show({ defect: { ...defect, id: 'mend-a-2' } })
        expect(title(next)).toBe('Edited')
        expect(await add(next)).toMatchObject({ id: 'mend-a-2', title: 'Edited' })
    })

    // The page stays on the screen after it, so the next task must not be taken for the one it mended.
    for (const [kind, filled] of [['defect', { defect }], ['breakage', { breakage }]] as const) {
        for (const how of ['onSuccess', 'onError'] as const) {
            it(`lets go of the ${kind} after ${how === 'onSuccess' ? 'a task was made' : 'a task was saved'}`, async () => {
                const page = show(filled)
                expect(await add(page)).toHaveProperty(kind)
                await answer(how, how === 'onError' ? { saved: 'it is saved' } : undefined)
                await page.find('[name="title"]').setValue('An unrelated task')
                await page.find('[name="goal"]').setValue('Something else.')
                const next = await add(page)
                for (const key of ['defect', 'mark', 'mending', 'merged', 'breakage', 'node', 'stop']) expect(next).not.toHaveProperty(key)
            })
        }
    }
})
