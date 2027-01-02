import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { diff } from './diff'
import TeamDiff from './components/TeamDiff.vue'
import Settings from './pages/Settings.vue'
import type { Previewed, Team, TeamChange, TeamPreview, TeamSetting } from './settings'

const answers = vi.hoisted(() => ({ ask: vi.fn(), reload: vi.fn(), request: undefined as undefined | (() => { only: string[] }) }))
vi.mock('./socket', () => ({
    frameProps: [],
    reload: answers.reload,
    useLive: (followed: { request(): { only: string[] } }) => {
        answers.request = followed.request
        return ref('live')
    },
}))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: answers.ask }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn(), visit: vi.fn() },
}))
enableAutoUnmount(afterEach)

const sheet = import.meta.glob('../css/settings.css', { query: '?raw', import: 'default', eager: true })['../css/settings.css'] as string

const preview = (more: Partial<TeamPreview> = {}): TeamPreview => ({
    old: '# ours\nworktree.carry: [node_modules]\n', new: '# ours\nworktree.carry: [node_modules, web/vendor]\n',
    created: false, base: 'abc', digest: 'd1', level: 'merge', keys: ['worktree.carry'],
    paths: [{ path: 'node_modules', ignored: true, present: true, why: '' }, { path: 'web/vendor', ignored: true, present: false, why: '' }],
    ci: null, holds: '', ...more,
})
let answer: Previewed
let asked: string[]
beforeEach(() => {
    asked = []
    answer = { preview: preview(), field: '', reason: '' }
    vi.mocked(router.post).mockReset()
    answers.reload.mockReset()
    answers.ask.mockReset().mockImplementation(async (path: string) => {
        if (path.endsWith('/accounts')) return { logins: [], error: '' }
        if (path.endsWith('/settings/scripts')) return { scripts: null, error: '' }
        if (path.endsWith('/settings/board')) return { board: null, error: '' }
        if (path.endsWith('/settings/place')) return null
        if (path.endsWith('/settings/home_tools')) return { managers: [], error: '' }
        asked.push(path)
        return answer
    })
})

const row = (key: string, value: string, more: Partial<TeamSetting> = {}): TeamSetting => ({ key, value, means: key + ' means.', set: false, kind: '', now: [], choices: [], ...more })
const team = (more: Partial<Team> = {}): Team => ({
    state: 'read', reason: '', commit: '0123456789abcdef', holds: '', askBase: false,
    rows: [
        row('git.branch_template', 'task/{id}'),
        row('worktree.carry', 'node_modules', { set: true }),
        row('git.flow', 'direct'),
    ],
    template: 'task/{id}', carry: ['node_modules'], fullRun: 'local', found: ['node_modules', 'web/vendor'], editable: true, why: '',
    ...more,
})
const change = (more: Partial<TeamChange> = {}): TeamChange => ({
    state: 'waiting', underWay: true, reason: '', url: 'https://github.com/o/r/pull/7', number: 7, branch: 'task/team-settings-1a2b',
    level: 'merge', keys: ['worktree.carry'], command: '', at: '2026-12-23T12:00:00Z',
    ...more,
})
const props = (more: Partial<Team> = {}, teamChange: TeamChange | null = null) => ({
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-12-23T12:00:00Z', own: { parallel: 1, checksWait: 30, account: '' },
    team: team(more), teamChange,
})
async function show(more: Partial<Team> = {}, last: TeamChange | null = null) {
    const page = mount(Settings, { props: props(more, last), attachTo: document.body })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const section = (page: Page) => page.find('[aria-labelledby="team-settings"]')
const button = (page: Page, name: string) => section(page).findAll('button').find((b) => b.text() === name)
const field = (page: Page, id: string) => page.find(id).element as HTMLInputElement
async function shown(page: Page) {
    await page.find('#team-fields').trigger('submit')
    await flushPromises()
}
const options = () => vi.mocked(router.post).mock.lastCall![2]!
async function refused(errors: Record<string, string>) {
    options().onError!(errors)
    options().onFinish!({} as never)
    await flushPromises()
}

describe('the diff', () => {
    const marked = (old: string, next: string) => diff(old, next, 1).map((l) => ({ same: ' ', add: '+', del: '-', gap: '~' })[l.kind] + l.text)

    it('shows an appended key with the line before it, and leaves out the rest', () => {
        expect(marked('a\nb\nc\n', 'a\nb\nc\nd\n')).toEqual(['~', ' c', '+d'])
    })
    it('changes the one of two equal comment lines that changed', () => {
        expect(marked('# c\nx: 1\n# c\ny: 1\n', '# c\nx: 1\n# c\ny: 2\n')).toEqual(['~', ' # c', '-y: 1', '+y: 2'])
    })
    it('says where the file ends without a line break', () => {
        expect(diff('a', 'a\nb')).toEqual([{ kind: 'del', text: 'a', open: true }, { kind: 'add', text: 'a' }, { kind: 'add', text: 'b', open: true }])
    })
    it('is all added for a new file', () => {
        expect(marked('', 'a\n\nb\n')).toEqual(['+a', '+', '+b'])
    })
})

describe('editing the team file', () => {
    it('gathers the edits and sends nothing by a change of a field', async () => {
        const page = await show()
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
        await page.find('#team-template').setValue('reel/{id}')
        // What is found and listed already is not offered again.
        expect(button(page, 'Add node_modules')).toBeUndefined()
        await button(page, 'Add web/vendor')!.trigger('click')
        await page.find('#team-path').setValue('  cache ')
        await page.find('#team-path').trigger('keydown.enter')
        await page.find('[aria-label="Remove node_modules"]').trigger('click')
        expect(router.post).not.toHaveBeenCalled()
        expect(asked).toEqual([])
        await shown(page)
        const query = new URL(asked[0]!, 'http://x').searchParams
        expect(asked[0]).toContain('/projects/p/settings/team/preview?')
        expect(query.get('branch_template')).toBe('reel/{id}')
        expect(query.getAll('carry')).toEqual(['web/vendor', 'cache'])
    })

    it('takes a path that was typed and not added', async () => {
        const page = await show()
        await page.find('#team-path').setValue('cache')
        await shown(page)
        expect(new URL(asked[0]!, 'http://x').searchParams.getAll('carry')).toEqual(['node_modules', 'cache'])
    })

    it('shows the lines, the absent path and how far it goes, and keeps the edits on Back', async () => {
        const page = await show()
        await button(page, 'Add web/vendor')!.trigger('click')
        await shown(page)
        const lines = section(page).findAll('.diff li').map((l) => l.text())
        expect(lines).toEqual(['# ours', '−Removed: worktree.carry: [node_modules]', '+Added: worktree.carry: [node_modules, web/vendor]'])
        expect(section(page).text()).toContain('web/vendor: Not in this folder, nothing is copied.')
        expect(section(page).text()).toContain('merges it once its checks pass')
        expect(document.activeElement).toBe(page.find('.set-preview').element)
        await button(page, 'Back')!.trigger('click')
        await flushPromises()
        expect(section(page).text()).toContain('web/vendor')
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeUndefined()
        expect(document.activeElement).toBe(button(page, 'Show the change')!.element)
    })

    it.each([
        ['commit', 'sends nothing'],
        ['branch', 'opens no pull request'],
        ['pull_request', 'for you to merge'],
    ] as const)('says how far a yes goes at %s', async (level, words) => {
        answer = { preview: preview({ level, paths: null, keys: null }), field: '', reason: '' }
        const page = await show()
        await page.find('#team-path').setValue('x')
        await shown(page)
        expect(section(page).text()).toContain(words)
    })

    it('shows text of the file as text', async () => {
        answer = { preview: preview({ new: '# <img src=x>\n' }), field: '', reason: '' }
        const page = await show()
        await page.find('#team-path').setValue('x')
        await shown(page)
        expect(section(page).find('img').exists()).toBe(false)
        expect(section(page).text()).toContain('<img src=x>')
    })

    it('sends what was shown, with its base and digest', async () => {
        const page = await show()
        await button(page, 'Add web/vendor')!.trigger('click')
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls.map(([p, d]) => [p, d])).toEqual([
            ['/projects/p/settings/team', { branch_template: '', carry: ['node_modules', 'web/vendor'], full_run: '', keys: {}, base: 'abc', digest: 'd1' }],
        ])
        options().onSuccess!({} as never)
        options().onFinish!({} as never)
        await flushPromises()
        expect(page.find('.set-preview').exists()).toBe(false)
        // The file that was sent comes back after the merge and takes the form along.
        await page.setProps(props({ carry: ['node_modules', 'web/vendor'] }, change({ state: 'merged', underWay: false })))
        await flushPromises()
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
    })

    it('keeps what was sent while the file is the old one, so that a failure can be tried again', async () => {
        const page = await show()
        await button(page, 'Add web/vendor')!.trigger('click')
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        options().onSuccess!({} as never)
        options().onFinish!({} as never)
        // The redirect brings the file anew, unchanged, as another object.
        await page.setProps(props({}, change({ state: 'sending' })))
        await flushPromises()
        await page.setProps(props({}, change({ state: 'failed', underWay: false, reason: 'No.' })))
        await flushPromises()
        await button(page, 'Try again')!.trigger('click')
        await flushPromises()
        expect(asked).toHaveLength(2)
        expect(new URL(asked[1]!, 'http://x').searchParams.getAll('carry')).toEqual(['node_modules', 'web/vendor'])
    })

    it('has nothing left to send once a path typed with a slash is merged', async () => {
        const page = await show()
        await page.find('#team-path').setValue('web/vendor/')
        await page.find('#team-path').trigger('keydown.enter')
        await page.setProps(props({ carry: ['node_modules', 'web/vendor'] }))
        await flushPromises()
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
    })

    it('says that the file has changed and shows it anew at once', async () => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        answer = { preview: preview({ digest: 'd2' }), field: '', reason: '' }
        await refused({ changed: 'The file has changed since.' })
        expect(asked).toHaveLength(2)
        expect(section(page).text()).toContain('The file has changed since.')
        expect(section(page).find('.diff').exists()).toBe(true)
        expect(section(page).text()).not.toContain('Nothing was done.')
        await button(page, 'Send to the team')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![1]).toMatchObject({ digest: 'd2' })
    })

    it.each([
        ['branch_template', '#team-template'],
        ['carry', '#team-path'],
    ] as const)('puts a refused %s at its field, from the preview and from the yes', async (key, id) => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        answer = { preview: null, field: key, reason: 'Not that one.' }
        await shown(page)
        expect(page.find(id).attributes('aria-invalid')).toBe('true')
        expect(section(page).find('[role="alert"]').text()).toBe('Not that one.')
        expect(document.activeElement).toBe(page.find(id).element)

        answer = { preview: preview(), field: '', reason: '' }
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        await refused({ [key]: 'Nor that.' })
        expect(section(page).find('[role="alert"]').text()).toBe('Nor that.')
        expect(page.find(id).exists()).toBe(true)
    })

    it.each(['team', 'file'])('keeps the change on view when the yes is refused under %s', async (key) => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        await refused({ [key]: 'The last change is still under way.' })
        expect(section(page).text()).toContain('still under way')
        expect(button(page, 'Send to the team')).toBeDefined()
    })

    it('says that it is reading, why it could not, and tries again', async () => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        let fail!: (e: Error) => void
        answers.ask.mockImplementation(() => new Promise((_, reject) => (fail = reject)))
        await page.find('#team-fields').trigger('submit')
        expect(section(page).text()).toContain('may take a while')
        fail(new Error('down'))
        await flushPromises()
        expect(section(page).text()).toContain('could not be read')
        answers.ask.mockResolvedValue(answer)
        await button(page, 'Try again')!.trigger('click')
        await flushPromises()
        expect(section(page).find('.diff').exists()).toBe(true)
    })

    it('drops an answer that comes after Back', async () => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        let done!: (v: Previewed) => void
        answers.ask.mockImplementation(() => new Promise((resolve) => (done = resolve)))
        await page.find('#team-fields').trigger('submit')
        await button(page, 'Back')!.trigger('click')
        done(answer)
        await flushPromises()
        expect(section(page).find('.diff').exists()).toBe(false)
    })

    it('keeps edits that are not sent through a refresh, and follows a new file without any', async () => {
        const page = await show()
        await page.setProps(props({ carry: ['vendor'], template: 'a/{id}' }))
        expect(field(page, '#team-template').value).toBe('a/{id}')
        await page.find('#team-template').setValue('mine/{id}')
        await page.setProps(props({ carry: [], template: 'b/{id}' }))
        expect(field(page, '#team-template').value).toBe('mine/{id}')
    })

    it('asks again when the level moves while a change is shown', async () => {
        const page = await show()
        await page.find('#team-path').setValue('x')
        await shown(page)
        await page.setProps({ autopilot: { position: 'off', suspended: '', reach: 'commit' } })
        await flushPromises()
        expect(asked).toHaveLength(2)
    })

    it('makes a new file even when nothing was changed, now or later', async () => {
        answer = { preview: preview({ old: '', new: 'git.base_branch: main\n', created: true, paths: [] }), field: '', reason: '' }
        const page = await show({ state: 'absent', carry: [] })
        expect(section(page).text()).toContain('There is no .ai/config.yaml yet. Reel uses its defaults. Set these now or later.')
        expect(button(page, 'Show the file')!.attributes('disabled')).toBeUndefined()
        await shown(page)
        expect(section(page).text()).toContain('This makes .ai/config.yaml:')
        expect(section(page).findAll('.diff li').map((l) => l.text())).toEqual(['+Added: git.base_branch: main'])
    })

    it('says why nothing can be changed', async () => {
        const page = await show({ editable: false, why: 'Runs need macOS.' })
        expect(section(page).find('input, button').exists()).toBe(false)
        expect(section(page).text()).toContain('Runs need macOS.')
    })
})

describe('where the full set runs', () => {
    const at = (fullRun: 'local' | 'ci', set = true): Partial<Team> => ({ fullRun, rows: [row('verify.full_run', fullRun, { set }), ...team().rows] })
    const chosen = (page: Page) => page.find('#team-full-run').text()
    async function rowsOf(page: Page) {
        await page.find('#team-full-run').trigger('click')
        return page.findAll('#team-full-run ~ * [role="option"]')
    }
    const chooseCI = async (page: Page) => (await rowsOf(page)).find((o) => o.text() === 'In CI')!.trigger('click')
    const tagged = (page: Page) => section(page).find('tr').text().includes('default')

    it('shows the value that holds, and that it is the default only while it is', async () => {
        const page = await show(at('local', false))
        expect(chosen(page)).toBe('On this Mac')
        expect((await rowsOf(page)).map((o) => o.text())).toEqual(['On this Mac', 'In CI'])
        await page.find('#team-full-run').trigger('click')
        expect(tagged(page)).toBe(true)
        await chooseCI(page)
        expect(tagged(page)).toBe(false)
        await page.setProps(props(at('ci')))
        expect(chosen(page)).toBe('In CI')
        expect(tagged(page)).toBe(false)
    })

    it('is shown in the same words where nothing can be changed', async () => {
        const page = await show({ ...at('ci'), editable: false, why: 'Runs need macOS.' })
        expect(section(page).find('tr').text()).toContain('In CI')
    })

    it('is an edit like the others: asked for, kept through a refresh and sent', async () => {
        const page = await show(at('local', false))
        await chooseCI(page)
        await page.setProps(props({ ...at('local', false), found: [] }))
        expect(chosen(page)).toBe('In CI')
        await shown(page)
        expect(new URL(asked[0]!, 'http://x').searchParams.get('full_run')).toBe('ci')
        await button(page, 'Send to the team')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![1]).toMatchObject({ full_run: 'ci' })
        await refused({ full_run: 'Not that one.' })
        expect(section(page).text()).toContain('Not that one.')
    })

    it('is not sent with another change: the checkout may be behind the file', async () => {
        const page = await show({ ...at('local'), carry: [] })
        await page.find('#team-template').setValue('x/{id}')
        await shown(page)
        expect(new URL(asked[0]!, 'http://x').searchParams.get('full_run')).toBe('')
    })

    it('takes over a newer value that nobody chose otherwise here, beside another edit', async () => {
        const page = await show(at('local', false))
        await page.find('#team-template').setValue('x/{id}')
        await page.setProps(props(at('ci')))
        expect(chosen(page)).toBe('In CI')
        await shown(page)
        const query = new URL(asked[0]!, 'http://x').searchParams
        expect([query.get('full_run'), query.get('branch_template')]).toEqual(['', 'x/{id}'])
    })

    it.each([
        ['none', 3, '', 'Reel saw no check on the last 3 pull requests into the default branch.'],
        ['none', 1, '', 'Reel saw no check on the last pull request into the default branch.'],
        ['unknown', 0, 'GitHub did not answer in time', "Reel cannot tell whether checks run on this project's pull requests: GitHub did not answer in time."],
    ] as const)('warns before it is sent when CI is %s, %i', async (seen, looked, why, words) => {
        answer = { preview: preview({ keys: ['verify.full_run'], ci: { seen, looked, why } }), field: '', reason: '' }
        const page = await show(at('local', false))
        await chooseCI(page)
        await shown(page)
        const warning = section(page).find(seen === 'none' ? '.banner.fails' : '.banner.unsure')
        expect(warning.text()).toContain(words)
        expect(warning.text()).toContain('Without CI nobody runs the full set')
        expect(button(page, 'Send to the team')!.attributes('disabled')).toBeUndefined()
    })

    it('says without a warning that checks run, and nothing for another key', async () => {
        answer = { preview: preview({ ci: { seen: 'runs', looked: 1, why: '' } }), field: '', reason: '' }
        const page = await show(at('local', false))
        await chooseCI(page)
        await shown(page)
        expect(section(page).find('.banner').exists()).toBe(false)
        expect(section(page).text()).toContain('Whether they are the full set, Reel cannot tell.')
        await button(page, 'Back')!.trigger('click')
        answer = { preview: preview(), field: '', reason: '' }
        await shown(page)
        expect(section(page).text()).not.toContain('full set')
    })
})

describe('the other keys', () => {
    /** Every row of the tab, as Reel sends it, with what the file holds of the other keys. */
    const rows = (now: Record<string, string[]> = {}): TeamSetting[] => {
        const other = (key: string, kind: TeamSetting['kind'], initial: string[], choices: string[] = []) =>
            row(key, (now[key] ?? initial).join(', ') || 'none', { kind, now: now[key] ?? initial, choices, set: !!now[key] })
        return [
            ...team().rows, row('verify.full_run', 'local'),
            other('git.base_branch', 'text', ['']), other('forge', 'choice', ['auto'], ['auto', 'github', 'gitlab', 'none']),
            other('hooks.ready', 'list', ['a.sh']), other('hooks.consolidate', 'list', []), other('hooks.ship', 'list', []),
            other('hooks.timeout', 'text', ['5m']), other('knowledge.require_frontmatter', 'choice', ['true'], ['true', 'false']),
        ]
    }
    async function choose(page: Page, id: string, name: string) {
        await page.find(id).trigger('click')
        await page.findAll(id + ' ~ * [role="option"]').find((o) => o.text() === name)!.trigger('click')
    }
    const query = (n = 0) => new URL(asked[n]!, 'http://x').searchParams

    it('has a field with its name for every key but git.flow', async () => {
        const page = await show({ rows: rows() })
        const without = section(page).findAll('tr').filter((tr) => {
            const label = tr.find('label')
            return !label.exists() || !tr.find('#' + label.attributes('for')).exists()
        })
        expect(section(page).findAll('tr')).toHaveLength(11)
        expect(without.map((tr) => tr.find('th').text())).toEqual(['git.flow'])
        expect(without[0]!.text()).toContain('git.flow means.')
        expect(page.find('#team-forge').text()).toBe('auto')
        expect(field(page, '#team-hooks-timeout').value).toBe('5m')
    })

    it('is shown in the same words where nothing can be changed', async () => {
        const page = await show({ rows: rows({ 'knowledge.require_frontmatter': ['false'] }), editable: false, why: 'Runs need macOS.' })
        expect(section(page).find('input, button').exists()).toBe(false)
        expect(section(page).text()).toContain('Not needed')
    })

    it('sends the keys that were changed and no other: the checkout may be behind the file', async () => {
        const page = await show({ rows: rows() })
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
        await choose(page, '#team-forge', 'none')
        await page.find('[aria-label="Remove a.sh"]').trigger('click')
        // Typed and not added, in a list of its own.
        await page.find('#team-hooks-ship').setValue(' scripts/b.sh ')
        await page.find('#team-git-base_branch').setValue(' trunk ')
        // Put back as it was, a key is not changed.
        await page.find('#team-hooks-timeout').setValue('1m')
        await page.find('#team-hooks-timeout').setValue('5m')
        await shown(page)
        expect(query().getAll('key').sort()).toEqual(['forge', 'git.base_branch', 'hooks.ready', 'hooks.ship'])
        expect(['forge', 'git.base_branch', 'hooks.ready', 'hooks.ship'].map((key) => query().getAll(key))).toEqual([['none'], ['trunk'], [], ['scripts/b.sh']])
        expect([query().get('branch_template'), query().getAll('carry')]).toEqual(['', []])
        await button(page, 'Send to the team')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![1]).toMatchObject({
            branch_template: '', carry: null,
            keys: { forge: ['none'], 'git.base_branch': ['trunk'], 'hooks.ready': [], 'hooks.ship': ['scripts/b.sh'] },
        })
    })

    it.each([
        ['git.base_branch', '#team-git-base_branch'],
        ['hooks.ready', '#team-hooks-ready'],
        ['forge', '#team-forge'],
    ] as const)('puts a refused %s at its field, from the preview and from the yes', async (key, id) => {
        const page = await show({ rows: rows() })
        await page.find('#team-template').setValue('x/{id}')
        const at = () => section(page).findAll('tr').find((tr) => tr.find(id).exists())!.find('[role="alert"]').text()
        answer = { preview: null, field: key, reason: 'Not that one.' }
        await shown(page)
        expect(at()).toBe('Not that one.')
        expect(section(page).findAll('[role="alert"]')).toHaveLength(1)
        if (key !== 'forge') expect(document.activeElement).toBe(page.find(id).element)

        answer = { preview: preview(), field: '', reason: '' }
        await shown(page)
        await button(page, 'Send to the team')!.trigger('click')
        await refused({ [key]: 'Nor that.' })
        expect(at()).toBe('Nor that.')
        // It goes with the next edit of the field.
        if (key === 'git.base_branch') {
            await page.find(id).setValue('main')
            expect(section(page).find('[role="alert"]').exists()).toBe(false)
        }
    })

    it('keeps an edit that is not sent through a refresh, and takes over the keys nobody edited here', async () => {
        const page = await show({ rows: rows() })
        await page.find('#team-hooks-timeout').setValue('1m')
        // For a moment the file could not be read.
        await page.setProps(props({ state: 'unreadable', reason: 'git did not answer.', rows: [] }))
        await page.setProps(props({ rows: rows({ forge: ['gitlab'], 'hooks.timeout': ['9m'], 'hooks.ready': ['new.sh'] }) }))
        expect(field(page, '#team-hooks-timeout').value).toBe('1m')
        expect(page.find('#team-forge').text()).toBe('gitlab')
        expect(section(page).text()).toContain('new.sh')
        await shown(page)
        expect(query().getAll('key')).toEqual(['hooks.timeout'])
        expect(query().getAll('hooks.timeout')).toEqual(['1m'])
    })

    it('has nothing to send after a moment in which the file could not be read', async () => {
        const page = await show({ rows: rows(), template: 'jig/{id}' })
        await page.setProps(props({ state: 'unreadable', reason: 'git did not answer.', rows: [], template: '', carry: [] }))
        await page.setProps(props({ rows: rows(), template: 'jig/{id}' }))
        expect(field(page, '#team-template').value).toBe('jig/{id}')
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
        await page.find('#team-path').setValue('x')
        await shown(page)
        expect([query().get('branch_template'), query().getAll('carry'), query().getAll('key')]).toEqual(['', ['node_modules', 'x'], []])
    })

    it('sends a list that was emptied and a template that was cleared as such, and not as left alone', async () => {
        const page = await show({ rows: rows(), template: 'jig/{id}' })
        await page.find('#team-template').setValue('')
        await page.find('[aria-label="Remove node_modules"]').trigger('click')
        await shown(page)
        expect([query().get('branch_template'), query().getAll('carry')]).toEqual(['task/{id}', ['']])
        await button(page, 'Send to the team')!.trigger('click')
        expect(vi.mocked(router.post).mock.lastCall![1]).toMatchObject({ branch_template: 'task/{id}', carry: [] })
    })

    it('takes over newer paths and a newer template beside an edit of another key', async () => {
        const page = await show({ rows: rows() })
        await page.find('#team-hooks-timeout').setValue('1m')
        await page.setProps(props({ rows: rows(), carry: ['node_modules', 'web/vendor'], template: 'jig/{id}' }))
        expect(field(page, '#team-template').value).toBe('jig/{id}')
        expect(page.find('[aria-label="Remove web/vendor"]').exists()).toBe(true)
        await shown(page)
        expect([query().get('branch_template'), query().getAll('carry'), query().getAll('key')]).toEqual(['', [], ['hooks.timeout']])
    })

    it('reads what is shown anew by the file it was worked out from, when that one cannot be read', async () => {
        const page = await show({ rows: rows() })
        await page.find('#team-hooks-timeout').setValue('1m')
        await shown(page)
        await page.setProps(props({ state: 'unreadable', reason: 'git did not answer.', rows: [], template: '', carry: [] }))
        await page.setProps({ autopilot: { position: 'off', suspended: '', reach: 'commit' } })
        await flushPromises()
        expect(query(1).getAll('key')).toEqual(['hooks.timeout'])
    })

    it('says before the yes what the change stops, and nothing where it stops nothing', async () => {
        answer = { preview: preview({ holds: 'Once this is in the file, Reel starts no run.' }), field: '', reason: '' }
        const page = await show({ rows: rows() })
        await choose(page, '#team-forge', 'none')
        await shown(page)
        expect(section(page).find('.banner.fails').text()).toBe('Once this is in the file, Reel starts no run.')
        expect(button(page, 'Send to the team')!.attributes('disabled')).toBeUndefined()
        await button(page, 'Back')!.trigger('click')
        answer = { preview: preview(), field: '', reason: '' }
        await shown(page)
        expect(section(page).find('.banner').exists()).toBe(false)
    })
})

describe('where the last change got', () => {
    it('is asked for by the live refresh', async () => {
        await show()
        expect(answers.request!().only).toContain('teamChange')
    })

    it.each(['sending', 'waiting'] as const)('closes the fields while it is %s, with the pull request', async (state) => {
        const page = await show({}, change({ state }))
        expect(field(page, '#team-template').disabled).toBe(true)
        expect(field(page, '#team-path').disabled).toBe(true)
        expect(button(page, 'Show the change')!.attributes('disabled')).toBeDefined()
        const link = section(page).find('a')
        expect(link.attributes('href')).toBe('https://github.com/o/r/pull/7')
        expect(link.text()).toBe('Pull request #7')
        expect(section(page).text()).toContain(state === 'waiting' ? 'waits for the checks' : 'taking the change out')
        expect(section(page).text()).toContain('23 Dec')
    })

    it('says merged and to pull, and reads the file again when it turns so', async () => {
        const page = await show({}, change())
        expect(answers.reload).not.toHaveBeenCalled()
        await page.setProps(props({}, change({ state: 'merged', underWay: false })))
        expect(answers.reload).toHaveBeenCalledWith(['team'])
        expect(section(page).text()).toContain('Merged')
        expect(section(page).text()).toContain('Pull main to use this in runs you start yourself.')
        expect(field(page, '#team-template').disabled).toBe(false)
    })

    it.each([
        ['opened', 'A check failed.', 'A check failed.'],
        ['opened', '', 'you merge it yourself'],
        ['pushed', '', 'you open it yourself'],
    ] as const)('says why it is %s', async (state, reason, words) => {
        const page = await show({}, change({ state, underWay: false, reason, url: '', number: 0 }))
        expect(section(page).text()).toContain(words)
        expect(section(page).find('a').exists()).toBe(false)
    })

    it('gives the command of a branch that was kept', async () => {
        const page = await show({}, change({ state: 'kept', underWay: false, url: '', number: 0, command: 'git merge task/x' }))
        expect(section(page).find('.cmd code').text()).toBe('git merge task/x')
    })

    it('gives the reason of a failure and a way to try again', async () => {
        const page = await show({}, change({ state: 'failed', underWay: false, reason: 'GitHub said <b>no</b>.', url: 'javascript:alert(1)' }))
        expect(section(page).text()).toContain('GitHub said <b>no</b>.')
        expect(section(page).find('a').exists()).toBe(false)
        expect(section(page).text()).toContain('To try again, set the values below')
        await page.find('#team-path').setValue('x')
        await button(page, 'Try again')!.trigger('click')
        await flushPromises()
        expect(asked).toHaveLength(1)
    })
})

describe('the changed lines', () => {
    // A row of an empty line holds no text, so only its own height keeps it in sight.
    it('gives a row to an empty line too', () => {
        const style = document.head.appendChild(Object.assign(document.createElement('style'), { textContent: sheet }))
        const lines = mount(TeamDiff, { props: { old: 'a\n\nb\n', new: 'a\n\nc\n' }, attachTo: document.body }).findAll('.diff li')
        const empty = lines.filter((l) => l.find('code').text() === '')
        expect(empty).toHaveLength(1)
        expect(parseFloat(getComputedStyle(empty[0]!.element).minHeight)).toBeGreaterThan(0)
        style.remove()
    })
})
