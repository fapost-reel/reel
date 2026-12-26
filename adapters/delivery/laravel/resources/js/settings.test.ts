import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Rail from './components/Rail.vue'
import Machine from './pages/Machine.vue'
import Settings from './pages/Settings.vue'
import type { Machine as MachineProps, Team, Token } from './settings'

const answers = vi.hoisted(() => ({ ask: vi.fn(), reload: vi.fn() }))
vi.mock('./socket', () => ({ frameProps: [], reload: answers.reload, useLive: () => ref('live') }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: answers.ask }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn(), visit: vi.fn() },
}))
enableAutoUnmount(afterEach)
beforeEach(() => {
    vi.mocked(router.post).mockReset()
    answers.ask.mockReset().mockImplementation(async (path: string) => (path.endsWith('/accounts') ? { logins: ['octocat', 'team-bot'], service: 'GitHub', signIn: 'gh auth login', error: '' } : { holds: '' }))
})

const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-23T12:00:00Z',
}
const team = (more: Partial<Team> = {}): Team => ({
    state: 'read', reason: '', commit: '0123456789abcdef', holds: '', askBase: false,
    rows: [
        { key: 'worktree.carry', value: 'node_modules', means: 'Copied.', set: true },
        { key: 'git.flow', value: 'direct', means: 'Flow.', set: false },
    ],
    template: 'task/{id}', carry: ['node_modules'], fullRun: 'local', found: [], editable: false, why: '',
    ...more,
})
const settings = (more: Partial<Team> = {}) =>
    mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '' }, team: team(more) } })

describe('a setting of your own', () => {
    it('is saved alone, as soon as it changes', async () => {
        const page = settings()
        await flushPromises()
        await page.find('#set-parallel').setValue('3')
        await page.find('#set-wait').setValue('90')
        await page.find('#set-level').setValue('branch')
        await page.find('#set-account').setValue('team-bot')
        expect(sent()).toEqual([
            ['/projects/p/settings/parallel', { value: '3' }],
            ['/projects/p/settings/checks_wait', { value: '90' }],
            ['/projects/p/reach', { level: 'branch' }],
            ['/projects/p/account', { login: 'team-bot' }],
        ])
    })

    it.each([
        ['#set-parallel', '99', '1', 'parallel'],
        ['#set-wait', 'soon', '30', 'checks_wait'],
        ['#set-level', 'branch', 'merge', 'autopilot'],
        ['#set-account', 'team-bot', '', 'start'],
    ])('shows why %s was refused, and the former value returns', async (field, typed, former, key) => {
        const page = settings()
        await flushPromises()
        await page.find(field).setValue(typed)
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ [key]: 'refused: not that one' })
        options.onFinish!({} as never)
        await flushPromises()
        expect((page.find(field).element as HTMLInputElement).value).toBe(former)
        expect(page.find('[role="alert"]').text()).toBe('not that one')
    })

    it('returns to what holds when Reel does not answer', async () => {
        const page = settings()
        await page.find('#set-parallel').setValue('4')
        vi.mocked(router.post).mock.lastCall![2]!.onNetworkError!(new Error() as never)
        await flushPromises()
        expect((page.find('#set-parallel').element as HTMLInputElement).value).toBe('1')
        expect(page.find('[role="alert"]').text()).toContain('Reel does not answer')
    })
})

describe('the account', () => {
    it('is read after the page is shown', async () => {
        const page = settings()
        expect(page.text()).toContain('Reading the accounts')
        await flushPromises()
        expect(page.findAll('#set-account option').map((o) => o.text())).toEqual(['Not chosen', 'octocat', 'team-bot'])
    })

    it('says how to sign in when none is known, and why when gh did not answer', async () => {
        answers.ask.mockResolvedValue({ logins: [], service: 'GitHub', signIn: 'gh auth login', error: '' })
        const none = settings()
        await flushPromises()
        expect(none.text()).toContain('gh auth login')
        answers.ask.mockResolvedValue({ logins: [], error: 'The accounts cannot be read: gh did not answer.' })
        const silent = settings()
        await flushPromises()
        expect(silent.text()).toContain('gh did not answer')
    })
})

describe('the account of a GitLab project', () => {
    it('is named for its forge, with its command to sign in', async () => {
        answers.ask.mockResolvedValue({ logins: [], service: 'GitLab', signIn: 'glab auth login --hostname git.acme.test', error: '' })
        const page = settings()
        await flushPromises()
        expect(page.text()).toContain('GitLab account')
        expect(page.text()).toContain('glab auth login --hostname git.acme.test')
        expect(page.text()).not.toContain('gh auth login')
    })
})

describe('the team settings', () => {
    it('are shown with what is a default, and without a field where Reel sends nothing', () => {
        const section = settings({ why: 'Runs need macOS.' }).find('[aria-labelledby="team-settings"]')
        expect(section.text()).toContain('Runs need macOS.')
        expect(section.text()).toContain('node_modules')
        expect(section.findAll('tr').map((r) => r.find('.tag').exists())).toEqual([false, true])
        expect(section.find('input, select, button').exists()).toBe(false)
        expect(section.text()).toContain('0123456789')
        expect(section.text()).not.toContain('There is no')
    })

    it('says that there is no file', () => {
        const page = settings({ state: 'absent' })
        expect(page.text()).toContain('There is no .ai/config.yaml yet. Reel uses its defaults.')
        expect(page.text()).toContain('node_modules')
    })

    it('gives the reason in place of the table, and your own settings still work', async () => {
        const page = settings({ state: 'unreadable', reason: 'The format of .ai/config.yaml is newer than this Reel.', rows: [] })
        const section = page.find('[aria-labelledby="team-settings"]')
        expect(section.text()).toContain('newer than this Reel')
        expect(section.find('table').exists()).toBe(false)
        await page.find('#set-parallel').setValue('2')
        expect(sent()).toHaveLength(1)
    })

    it('has a red bar for a rule that holds runs back, also one only GitHub could tell', async () => {
        const staging = settings({ holds: 'git.flow is staging, so Reel starts no run in this project.' })
        expect(staging.find('.banner.fails').text()).toContain('starts no run')
        expect(settings().find('.banner.fails').exists()).toBe(false)
        answers.ask.mockImplementation(async (path: string) =>
            path.endsWith('/base') ? { holds: 'git.base_branch is "develop": choose the level Commit or Branch.' } : { logins: [], error: '' },
        )
        const base = settings({ askBase: true })
        await flushPromises()
        expect(base.find('.banner.fails').text()).toContain('choose the level Commit or Branch')
    })
})

const token = (more: Partial<Token>): Token => ({ state: 'saved', saved: '2026-12-01T10:00:00Z', until: '2027-11-26T10:00:00Z', reason: '', commands: ['claude setup-token', 'security add'], ...more })
const machine = (more: Partial<Token> = {}) => {
    const props: MachineProps = { parallel: 16, token: token(more), address: 'http://reel.localhost:4747', data: '/data' }
    const reel = { build: { commit: 'abc1234', at: '2026-12-22T10:00:00Z', changed: false }, inTheWay: [], copy: null, unread: '', backups: '/data/backups' }
    return mount(Machine, { props: { ...frame, machine: props, reel } })
}

describe('this Mac', () => {
    it('saves the limit and shows the address and the data folder', async () => {
        const page = machine()
        await page.find('#set-machine').setValue('8')
        expect(sent()).toEqual([['/machine/parallel', { value: '8' }]])
        expect(page.text()).toContain('http://reel.localhost:4747')
        expect(page.text()).toContain('/data')
        expect(page.text()).toContain('Saved 1 Dec 2026, valid until about 26 Nov 2027')
    })

    it.each([
        ['missing', 'Not saved'],
        ['expired', 'Expired'],
        ['unreadable', 'Cannot be told'],
    ] as const)('says that the token is %s, why, and the command', (state, words) => {
        const page = machine({ state, saved: null, until: null, reason: 'Because of that.' })
        expect(page.text()).toContain(words)
        expect(page.text()).toContain('Because of that.')
        expect(page.text()).toContain('claude setup-token')
    })

    it('has no data for the token where no Keychain is read, and the limit still changes', async () => {
        const page = machine({ state: 'unknown', saved: null, until: null, reason: 'This data directory shows a demo.', commands: [] })
        expect(page.find('.nod').attributes('title')).toBe('This data directory shows a demo.')
        expect(page.text()).toContain('This data directory shows a demo.')
        expect(page.text()).not.toContain('setup-token')
        await page.find('#set-machine').setValue('2')
        expect(sent()).toHaveLength(1)
    })
})

describe('the rail', () => {
    it('leads to all projects, the runs, what waits, the conversations, the queue, the release, the specs, the knowledge, the settings and this Mac, and marks where you are', () => {
        const links = mount(Rail, { props: { href: '/projects/p', section: 'settings' } }).findAll('a')
        expect(links.map((l) => [l.attributes('aria-label'), l.attributes('href'), l.attributes('aria-current')])).toEqual([
            ['All projects', '/', undefined],
            ['Runs', '/projects/p', undefined],
            ['Waiting for you', '/projects/p/waiting', undefined],
            ['Conversations', '/projects/p/conversations', undefined],
            ['Queue', '/projects/p/queue', undefined],
            ['Release', '/projects/p/release', undefined],
            ['Specs', '/projects/p/specs', undefined],
            ['Knowledge', '/projects/p/knowledge', undefined],
            ['Settings', '/projects/p/settings', 'page'],
            ['This Mac', '/projects/p/machine', undefined],
        ])
    })
})

describe('the depth of the route', () => {
    it('is chosen as Full or Lean, saved at once, and says why it was refused', async () => {
        const page = mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '', depth: 'full' }, team: team() } })
        await flushPromises()
        const field = page.find<HTMLSelectElement>('#set-depth')
        expect(field.findAll('option').map((o) => o.text())).toEqual(['Full', 'Lean'])
        await field.setValue('lean')
        expect(sent()).toEqual([['/projects/p/settings/route_depth', { value: 'lean' }]])
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ route_depth: 'refused: not that one' })
        options.onFinish!({} as never)
        await flushPromises()
        expect(field.element.value).toBe('full')
        expect(page.find('[role="alert"]').text()).toBe('not that one')
    })
})

describe('the access of the checks', () => {
    it('is Closed or Open, says what Open gives away, and is saved at once', async () => {
        const page = mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '', access: 'closed' }, team: team() } })
        await flushPromises()
        const field = page.find<HTMLSelectElement>('#set-access')
        expect(field.findAll('option').map((o) => o.text())).toEqual(['Closed', 'Open'])
        expect(field.element.value).toBe('closed')
        for (const word of ['local network', "Reel's own", 'one at a time', 'may reach the internet', 'A second Reel', "agent's rights stay as they are"]) expect(page.text()).toContain(word)
        await field.setValue('open')
        expect(sent()).toEqual([['/projects/p/settings/check_access', { value: 'open' }]])
    })

    it('is Closed in next, with why, whatever was chosen', async () => {
        const why = 'Next keeps this closed whatever is chosen.'
        const page = mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '', access: 'open', accessClosedBy: why }, team: team() } })
        await flushPromises()
        expect(page.find('#set-access').exists()).toBe(false)
        expect(page.text().replace(/\s+/g, ' ')).toContain('Access of checks Closed ' + why)
    })
})

describe('what the agent you talk with remembers', () => {
    it('is one for the whole task unless said otherwise, in the words of the design, and saved at once', async () => {
        const page = mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '' }, team: team() } })
        await flushPromises()
        const field = page.find<HTMLSelectElement>('#set-conversations')
        expect(field.findAll('option').map((o) => o.text())).toEqual(['One for the whole task', 'A new one every time'])
        expect(field.element.value).toBe('one')
        expect(page.text().replace(/\s+/g, ' ')).toContain(
            'What the agent you talk with remembers. One for the whole task: the talk about the new task, its design and every later stage goes on as one, ' +
                'and Reel keeps what was said on this Mac until the task is over. A new one every time: it knows only what you agreed on before, and nothing said is kept.',
        )
        await field.setValue('new')
        expect(sent()).toEqual([['/projects/p/settings/conversations', { value: 'new' }]])
    })

    it('shows why it was refused, and the former value returns', async () => {
        const page = mount(Settings, { props: { ...frame, own: { parallel: 1, checksWait: 30, account: '', conversations: 'new' }, team: team() } })
        await flushPromises()
        await page.find('#set-conversations').setValue('one')
        const options = vi.mocked(router.post).mock.lastCall![2]!
        options.onError!({ conversations: 'refused: not that one' })
        options.onFinish!({} as never)
        await flushPromises()
        expect((page.find('#set-conversations').element as HTMLSelectElement).value).toBe('new')
        expect(page.find('[role="alert"]').text()).toBe('not that one')
    })
})
