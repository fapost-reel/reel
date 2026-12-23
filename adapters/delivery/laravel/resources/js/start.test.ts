import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AddProject from './components/AddProject.vue'
import RunTask from './components/RunTask.vue'
import type { TaskList } from './types'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)

const project = { id: 'p', name: 'app', path: '/app' }
let list: TaskList
let logins: string[]
const fetched = vi.fn(async (path: string) => ({ ok: true, json: async () => (path.endsWith('/accounts') ? { logins, error: '' } : list) }))

beforeEach(() => {
    vi.stubGlobal('fetch', fetched)
    fetched.mockClear()
    vi.mocked(router.post).mockReset()
    list = {
        dir: '/app/.ai/workspace/tasks', account: '', reach: 'pull_request', error: '',
        tasks: [
            { id: 'big', title: 'A big one', class: 'T3', why: 'No route for class T3 at the checkout\'s commit.' },
            { id: 'small', title: 'A small one', class: 'T1', why: '' },
        ],
    }
    logins = ['ada', 'bob']
})
afterEach(() => vi.unstubAllGlobals())

const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const answer = (errors?: Record<string, string>) => {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
}

async function opened() {
    const page = mount(RunTask, { props: { project }, attachTo: document.body })
    expect(fetched).not.toHaveBeenCalled()
    await page.find('.run-task-button').trigger('click')
    await flushPromises()
    return page
}

describe('the list of tasks', () => {
    it('is read when it is opened, and says why a task cannot be started', async () => {
        const page = await opened()
        expect(fetched).toHaveBeenCalledTimes(1)
        const [big, small] = page.findAll('button.task')
        expect(big.attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('No route for class T3')
        expect(small.attributes('disabled')).toBeUndefined()
    })

    it('says where Reel looks when there is no task', async () => {
        list.tasks = []
        const page = await opened()
        expect(page.text()).toContain('No tasks yet')
        expect(page.text()).toContain('/app/.ai/workspace/tasks')
    })

    it('starts once, with the buttons inactive while it starts, and closes on success', async () => {
        const page = await opened()
        const small = page.findAll('button.task')[1]
        await small.trigger('click')
        await small.trigger('click')
        expect(sent()).toEqual([['/projects/p/runs', { task: 'small' }]])
        expect(small.attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('Starting small')
        answer()
        await flushPromises()
        expect(page.find('[role="dialog"]').exists()).toBe(false)
    })

    it('keeps a refusal in the list', async () => {
        const page = await opened()
        await page.findAll('button.task')[1].trigger('click')
        answer({ start: 'The checkout is not clean.' })
        await flushPromises()
        expect(page.find('[role="alert"]').text()).toBe('The checkout is not clean.')
        expect(page.find('[role="dialog"]').exists()).toBe(true)
    })

    it('asks for the account, keeps it and starts again', async () => {
        vi.useFakeTimers()
        const page = await opened()
        await page.findAll('button.task')[1].trigger('click')
        answer({ start: 'Choose the GitHub account.', accounts: 'ada,bob' })
        await flushPromises()
        await page.findAll('.accounts button')[1].trigger('click')
        answer()
        await vi.runAllTimersAsync()
        expect(sent().slice(1)).toEqual([
            ['/projects/p/account', { login: 'bob' }],
            ['/projects/p/runs', { task: 'small' }],
        ])
        vi.useRealTimers()
    })

    it('lets the account be chosen before a start asks for it', async () => {
        const page = await opened()
        expect(page.text()).toContain('No account is chosen')
        await page.findAll('button').find((b) => b.text() === 'Choose')!.trigger('click')
        await flushPromises()
        await page.findAll('.accounts button')[0].trigger('click')
        expect(sent()).toEqual([['/projects/p/account', { login: 'ada' }]])
    })

    it('shows the chosen account and lets it be changed', async () => {
        list.account = 'ada'
        const page = await opened()
        expect(page.text()).toContain('Work is sent as ada')
        await page.findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
        await flushPromises()
        expect(page.findAll('.accounts button').map((b) => b.text())).toEqual(['ada', 'bob'])
    })
})

describe('adding a project', () => {
    it('sends the path once, and keeps what was typed when it is refused', async () => {
        const page = mount(AddProject)
        const input = page.find('input')
        await input.setValue('  ~/code/app ')
        await page.find('form').trigger('submit')
        await page.find('form').trigger('submit')
        expect(sent()).toEqual([['/projects', { path: '~/code/app' }]])
        answer({ path: '~/code/app is already a project.' })
        await flushPromises()
        expect(page.find('[role="alert"]').text()).toContain('already a project')
        expect((input.element as HTMLInputElement).value).toBe('  ~/code/app ')
    })
})

describe('the account the work goes as', () => {
    it('is not asked for a commit, and the list offers no level', async () => {
        list.account = 'ada'
        const page = await opened()
        expect(page.text()).toContain('Work is sent as ada')
        // The level is the project's and stands in the header, not in the list of tasks.
        expect(page.text()).not.toContain('goes as far as')
        list.reach = 'commit'
        fetched.mockClear()
        expect((await opened()).text()).not.toContain('Work is sent as')
    })
})

describe('a task with no goal', () => {
    it('can be started, and says what it lacks', async () => {
        list.tasks = [{ id: 'small', title: 'A small one', class: 'T1', why: '', warning: 'It has no goal. Write it under ## Goal in its task.md.' }]
        const page = await opened()
        expect(page.find('button.task').attributes('disabled')).toBeUndefined()
        expect(page.find('.tasks li').text()).toContain('## Goal in its task.md')
    })
})
