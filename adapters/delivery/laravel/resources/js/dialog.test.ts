import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import NewTask from './pages/NewTask.vue'
import type { Frame, Routes } from './types'
import { daemon, socket, Socket, type Asked } from './testterminal'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
// The screen itself is the terminal's to test.
vi.mock('./components/Terminal.vue', () => ({ default: { template: '<div class="screen"></div>' } }))
enableAutoUnmount(afterEach)

let asked: Asked[]
beforeEach(() => {
    sessionStorage.clear()
    vi.mocked(router.post).mockReset()
    document.head.innerHTML = '<meta name="csrf-token" content="t0ken">'
    asked = daemon()
})
afterEach(() => vi.unstubAllGlobals())

const routes: Routes = { error: '', classes: [{ class: 'T1', stages: [] }] }
const frame: Frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free', suspended: '', reach: 'pull_request' },
    runs: [], decided: [], decidedCount: 0, now: '2026-01-01T12:00:00Z',
}
const show = (startable = '') => mount(NewTask, { props: { ...frame, routes, queued: null, startable }, attachTo: document.body })

const input = (page: VueWrapper, name: string) => page.find<HTMLInputElement>('[name="' + name + '"]')
const values = (page: VueWrapper) => ['title', 'id', 'goal'].map((name) => input(page, name).element.value)
const button = (page: VueWrapper, text: string) => page.findAll('button').find((b) => b.text() === text)!
const dialog = (page: VueWrapper) => page.find('.agent-dialog')
// The list at the side has a Close of its own.
const close = (page: VueWrapper) => dialog(page).findAll('button').find((b) => b.text() === 'Close')!.trigger('click')
const said = (page: VueWrapper) => dialog(page).findAll('[role="status"], [role="alert"]').map((p) => p.text())

async function discuss(page: ReturnType<typeof show>) {
    await button(page, 'Discuss with the agent').trigger('click')
    await flushPromises()
    socket().accept()
    socket().tell({ type: 'started' })
    await flushPromises()
}
async function brief(result: unknown) {
    socket().tell({ type: 'result', result })
    socket().tell({ type: 'ended', why: '' })
    await flushPromises()
}
const agents = { title: 'Export the report', id: 'export-report', goal: 'People copy it by hand.' }
async function answer(errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}

describe('opening the dialog', () => {
    it('sends what the form says, with the token of the page, and starts nothing else', async () => {
        const page = show()
        await input(page, 'title').setValue('Мой отчёт')
        await discuss(page)
        expect(asked.map((a) => [a.path, a.init.method])).toEqual([['/projects/p/tasks/dialog', 'POST']])
        expect(asked[0].init.headers).toMatchObject({ 'X-CSRF-TOKEN': 't0ken', 'Content-Type': 'application/json' })
        expect(JSON.parse(asked[0].init.body as string)).toEqual({ title: 'Мой отчёт', id: '', goal: '' })
        expect(router.post).not.toHaveBeenCalled()
    })

    it('is off where runs cannot be started, with the reason', () => {
        const page = show('This Reel has no machine to run on.')
        expect(button(page, 'Discuss with the agent').attributes('disabled')).toBeDefined()
        expect(dialog(page).text()).toContain('This Reel has no machine to run on.')
    })

    it('says what it waits for, and closes back to the button', async () => {
        const page = show()
        await button(page, 'Discuss with the agent').trigger('click')
        expect(said(page)).toEqual(['Starting the agent. Reel makes a copy of the project first.'])
        await close(page)
        await flushPromises()
        expect(button(page, 'Discuss with the agent').exists()).toBe(true)
        expect(Socket.all.filter((s) => !s.closed)).toEqual([])
        expect(said(page)).toEqual([])
    })

    it('says why it could not start, and tries again', async () => {
        asked = daemon(async () => ({ id: '', error: 'Save the token of the nodes first.' }))
        const page = show()
        await button(page, 'Discuss with the agent').trigger('click')
        await flushPromises()
        expect(dialog(page).find('[role="alert"]').text()).toBe('Save the token of the nodes first.')
        expect(page.find('.screen').exists()).toBe(false)
        await button(page, 'Try again').trigger('click')
        await flushPromises()
        expect(asked).toHaveLength(2)
    })

    it('says that the connection broke and that the form is as it was', async () => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        socket().drop()
        await flushPromises()
        expect(dialog(page).find('[role="alert"]').text()).toBe('The connection broke, so Reel stopped the agent. The form is as it was.')
        expect(values(page)[0]).toBe('Mine')
        expect(button(page, 'Start again').exists()).toBe(true)
    })

    it('says a notice and the reason of an agent broken off, keeping its screen', async () => {
        const page = show()
        await discuss(page)
        socket().tell({ type: 'notice', text: 'The brief has no title.' })
        await flushPromises()
        expect(said(page)).toContain('The brief has no title.')
        socket().tell({ type: 'ended', why: 'The dialog ran for four hours.' })
        await flushPromises()
        expect(dialog(page).find('[role="alert"]').text()).toBe('The dialog ran for four hours.')
        expect(page.find('.screen').exists()).toBe(true)
        expect(button(page, 'Start again').exists()).toBe(true)
    })

    it('says that the agent ended without a brief', async () => {
        const page = show()
        await discuss(page)
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        expect(said(page)).toContain('The agent ended without a brief. The form is as it was.')
    })
})

describe('leaving the terminal by the keyboard', () => {
    it('lands on Close, which stands between the screen and the form', async () => {
        const page = show()
        await discuss(page)
        ;(page.findComponent('.screen') as unknown as VueWrapper).vm.$emit('leave')
        const at = document.activeElement!
        expect(at.textContent).toBe('Close')
        expect(page.find('.screen').element.compareDocumentPosition(at) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
        expect(at.compareDocumentPosition(input(page, 'title').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    })
})

describe('the brief', () => {
    it('is written at once into an empty form, and the route and the priority stay', async () => {
        const page = show()
        await page.find('[data-field="priority"] button').trigger('click')
        await button(page, 'Lean').trigger('click')
        await discuss(page)
        await brief({ ...agents, depth: 'hotfix', priority: 5 })
        expect(values(page)).toEqual([agents.title, agents.id, agents.goal])
        expect(button(page, 'Lean').attributes('aria-pressed')).toBe('true')
        expect(page.find('[data-field="priority"] [aria-pressed="true"]').text()).toBe('0')
        expect(said(page)).toContain('The brief is in the form. Check it, then add it to the queue or start it.')
        expect(router.post).not.toHaveBeenCalled()
        expect(asked).toHaveLength(1)
    })

    it('clears the errors of the fields it writes', async () => {
        const page = show()
        await button(page, 'Add to queue').trigger('click')
        await answer({ title: 'Give the task a title.', goal: 'Say what and why.' })
        await discuss(page)
        await brief(agents)
        expect(page.findAll('[aria-invalid="true"]')).toHaveLength(0)
    })

    it.each(['title', 'id', 'goal'])('waits for a yes when the person typed the %s', async (name) => {
        const page = show()
        await discuss(page)
        await input(page, name).setValue('mine')
        const before = values(page)
        await brief(agents)
        expect(values(page)).toEqual(before)
        expect(said(page).join()).toContain('The agent wrote a brief. The form has your text.')
        await button(page, "Use the agent's brief").trigger('click')
        expect(values(page)).toEqual([agents.title, agents.id, agents.goal])
    })

    it('is dropped by Keep mine', async () => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        const before = values(page)
        await brief(agents)
        await button(page, 'Keep mine').trigger('click')
        expect(values(page)).toEqual(before)
        expect(said(page)).toEqual(['The form is as you had it.'])
    })

    it('stays offered when the person closes the terminal', async () => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        await brief(agents)
        await close(page)
        expect(button(page, "Use the agent's brief").exists()).toBe(true)
    })

    it('is asked about before a reload while it waits for a choice', async () => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        await brief(agents)
        const asks = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
        expect(asks()).toBe(true)
        await button(page, 'Keep mine').trigger('click')
        expect(asks()).toBe(false)
    })

    it('without an id leaves the id of the form, which may hold the number of an issue', async () => {
        const page = show()
        await input(page, 'id').setValue('SRD-12-report')
        await discuss(page)
        await brief({ title: 'Export the report', goal: 'Because.' })
        await button(page, "Use the agent's brief").trigger('click')
        expect(values(page)).toEqual(['Export the report', 'SRD-12-report', 'Because.'])
    })

    it('without an id lets the id follow the title when the form has none', async () => {
        const page = show()
        await discuss(page)
        await brief({ title: 'Export the report', goal: 'Because.' })
        expect(values(page)).toEqual(['Export the report', 'export-the-report', 'Because.'])
    })

    it.each([null, 'a brief', {}, { title: 'T' }, { title: 'T', goal: 3 }, { title: 'T', goal: 'G', id: 7 }])('changes nothing when it is %j', async (result) => {
        const page = show()
        await discuss(page)
        await brief(result)
        expect(values(page)).toEqual(['', '', ''])
        expect(said(page)).toEqual(["The agent's brief could not be read. The form is as it was."])
    })
})

describe('the form beside a dialog', () => {
    it('is kept when a creation fails, and the dialog stays', async () => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        await button(page, 'Add to queue').trigger('click')
        await answer({ start: 'The checkout is not clean.' })
        expect(values(page)[0]).toBe('Mine')
        expect(socket().closed).toBe(false)
    })

    it.each([
        ['is created', undefined],
        ['is saved but not started', { saved: 'The task is saved.' }],
    ])('closes once the task %s', async (_, errors) => {
        const page = show()
        await input(page, 'title').setValue('Mine')
        await discuss(page)
        await brief(agents)
        await button(page, 'Start again').trigger('click')
        await flushPromises()
        await button(page, 'Add to queue').trigger('click')
        await answer(errors)
        expect(socket().closed).toBe(true)
        expect(button(page, 'Discuss with the agent').exists()).toBe(true)
        expect(button(page, "Use the agent's brief")).toBeUndefined()
    })
})

describe('a conversation the new task takes over', () => {
    const named = () => {
        asked = daemon(async () => ({ id: 't1', talk: 'talk-9', error: '' }))
    }
    const created = async (page: ReturnType<typeof show>) => {
        await input(page, 'title').setValue('Export the report')
        await button(page, 'Add to queue').trigger('click')
        return vi.mocked(router.post).mock.lastCall![1] as unknown as Record<string, unknown>
    }

    it('is named to the task that is created, also after the dialog was closed', async () => {
        named()
        const page = show()
        await discuss(page)
        await close(page)
        expect((await created(page)).talk).toBe('talk-9')
    })

    it('is named to the next dialog, which goes on from it and may move the name', async () => {
        named()
        const page = show()
        await discuss(page)
        await close(page)
        asked = daemon(async () => ({ id: 't2', talk: 'talk-10', error: '' }))
        await discuss(page)
        expect(JSON.parse(asked[0].init.body as string)).toEqual({ title: '', id: '', goal: '', talk: 'talk-9' })
        await close(page)
        expect((await created(page)).talk).toBe('talk-10')
    })

    it('is kept over a reload, as the form is, and gone with the task', async () => {
        named()
        const page = show()
        await discuss(page)
        page.unmount()
        const again = show()
        expect((await created(again)).talk).toBe('talk-9')
        await answer()
        expect((await created(again)).talk).toBe('')
    })
})
