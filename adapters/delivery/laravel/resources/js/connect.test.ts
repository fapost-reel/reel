import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import BeingConnected from './components/BeingConnected.vue'
import type { Look, Plan, Reading } from './connect'
import Connect from './pages/Connect.vue'
import Empty from './pages/Empty.vue'
import Projects from './pages/Projects.vue'
import { Socket, socket } from './testterminal'

const post = vi.hoisted(() => vi.fn())
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post, visit: vi.fn() }, usePage: () => ({ url: '/' }),
}))
vi.mock('./socket', () => ({ frameProps: [], reload: vi.fn(), useLive: () => ref('live') }))
vi.mock('./switching', () => ({ short: (c: string) => c, useSwitching: () => ({ switching: ref(null), busy: ref(false), refusal: ref(''), press: vi.fn() }) }))
// The screen itself is the terminal's to test.
vi.mock('./components/Terminal.vue', () => ({ default: { template: '<div class="screen"></div>' } }))
enableAutoUnmount(afterEach)

const plan: Plan = {
    jig: '1.5.0', base: 'b07f3aa000', on: 'main', branch: 'reel/attach', digest: 'd1',
    questions: [{ id: 'q1', path: '.claude/skills/x/SKILL.md', what: 'was changed', was: 'a\n', now: '<img src=x>\n', unknown: false }],
    goes: [{ path: '.ai/scripts/', count: 19 }], cleared: [], comes: ['AGENTS.md'], notes: [], mentions: [], openTasks: [],
    uncommitted: 0, unpushed: [], ownHooks: false, bare: false, added: [], changed: [], profiles: [], kept: [], blank: [],
}
const bare: Plan = {
    ...plan, jig: '', questions: [], goes: [], comes: [], uncommitted: 3, bare: true, digest: 'b1',
    added: [
        { path: '.ai/knowledge/GLOSSARY.md', content: '# Glossary\n\n<img src=x>\nthe last line of the form\n' },
        { path: '.ai/config.yaml', content: 'profiles: [generic, node]\n' },
        { path: '.mcp.json', content: '{"mcpServers":{}}\n' },
    ],
    changed: [{ path: 'AGENTS.md', was: '# Ours\n', now: '# Ours\n\n## Run by Reel\n' }],
    profiles: [{ name: 'generic', because: '' }, { name: 'node', because: 'package.json' }],
    kept: ['.ai/knowledge/RULES.md'],
    blank: ['.ai/knowledge/GLOSSARY.md'],
}
const look = (state: Look['state'], more: Partial<Look> = {}): Look => ({
    state, error: '', moved: false, path: '/work/a b', name: 'a b', project: '', add: true, noted: false, noRepository: false,
    plan: state === 'plan' ? plan : null,
    branch: state === 'plan' || state === 'refused' ? null : { on: 'main', commit: '9d20c7e000', files: 14, since: '2026-01-01T00:00:00Z' },
    unpushed: [], barred: '', ...more,
})

/** What each address answers, in turn; the last one stays. */
let answers: Record<string, unknown[]>
const asked: { path: string; body: unknown }[] = []
beforeEach(() => {
    Socket.all = []
    vi.stubGlobal('WebSocket', Socket)
    answers = { '/connect/request': [{ error: '', remote: 'none', pull: 'none', url: '' }] }
    asked.length = 0
    vi.stubGlobal('fetch', vi.fn(async (address: string, init?: { body?: string }) => {
        const [path] = address.split('?') as [string]
        asked.push({ path: address, body: init?.body && JSON.parse(init.body) })
        const all = answers[path]!
        const answer = all.length > 1 ? all.shift() : all[0]
        return { ok: true, json: async () => answer }
    }))
})

async function show(first: Look) {
    answers['/connect/look'] = [first]
    const page = mount(Connect, { props: { path: first.path } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const primary = (page: Page) => page.findAll('.btn.primary')
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!

describe('connecting a folder', () => {
    it.each<[string, Look, string]>([
        ['a plan', look('plan'), 'Connect'],
        ['no Jig', look('plan', { plan: bare }), 'Read the code'],
        ['no Jig and nothing to read', look('plan', { plan: { ...bare, blank: [] } }), 'Connect'],
        ['a refusal', look('refused', { error: 'No.' }), 'Look again'],
        ['a waiting branch', look('waits'), 'Open a pull request'],
        ['no origin', look('waits', { barred: 'No remote.' }), 'Look again'],
        ['an old branch', look('old'), 'Look again'],
        ['a foreign branch', look('foreign'), 'Look again'],
        ['merged on the server', look('pull'), 'Look again'],
        ['connected', look('connected'), 'Add to my projects'],
    ])('has one main button for %s', async (_, answer, name) => {
        const page = await show(answer)
        expect(primary(page).map((b) => b.text())).toEqual([name])
        expect(asked[0]!.path).toBe('/connect/look?path=%2Fwork%2Fa%20b')
    })

    it('connects only with every yes, and takes none over to a changed plan', async () => {
        const page = await show(look('plan'))
        expect(page.find('img').exists()).toBe(false)
        expect(primary(page)[0]!.attributes('disabled')).toBeDefined()
        await page.find('input[type="checkbox"]').setValue(true)
        answers['/connect'] = [look('plan', { moved: true, plan: { ...plan, digest: 'd2' } })]
        await primary(page)[0]!.trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.body).toEqual({ path: '/work/a b', base: 'b07f3aa000', digest: 'd1', yes: ['q1'] })
        expect(page.text()).toContain('The plan changed')
        expect(page.find<HTMLInputElement>('input[type="checkbox"]').element.checked).toBe(false)
        expect(primary(page)[0]!.attributes('disabled')).toBeDefined()
    })

    it('shows every file of a folder without Jig whole, and connects what was shown', async () => {
        const page = await show(look('plan', { plan: bare }))
        for (const file of [...bare.added, ...bare.changed]) {
            const one = page.findAll('details').find((d) => d.find('summary').text() === file.path)!
            expect(one, file.path).toBeDefined()
        }
        expect(page.find('img').exists()).toBe(false)
        const text = page.text()
        for (const part of ['the last line of the form', 'profiles: [generic, node]', '"mcpServers"', '## Run by Reel', 'package.json', '.ai/knowledge/RULES.md', 'Files with uncommitted work: 3']) {
            expect(text).toContain(part)
        }
        expect(text).not.toContain('stops working')
        expect(button(page, 'Add it without changing it')).toBeDefined()
        answers['/connect'] = [look('waits')]
        await button(page, 'Connect without it').trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect')!.body).toEqual({ path: '/work/a b', base: 'b07f3aa000', digest: 'b1', yes: [], decisions: [] })
    })

    it('offers to make a repository only where there is none', async () => {
        const without = await show(look('refused', { noRepository: true }))
        expect(without.text()).toContain('git init -b main')
        const other = await show(look('refused'))
        expect(other.text()).not.toContain('git init')
    })

    it.each([
        ['the page without projects', () => mount(Empty)],
        ['All projects', () => mount(Projects, { props: { projects: [], notice: null, now: '2026-01-01T12:00:00Z' } })],
    ])('lists a folder being connected on %s, and forgets it', async (_, open) => {
        const row = { path: '/work/a b', name: 'a b', state: 'waits', why: '', since: '2026-01-01T00:00:00Z' }
        answers['/connect/rows'] = [{ error: '', rows: [row] }, { error: '', rows: [] }]
        answers['/connect/forget'] = [{ error: '' }]
        const page = open()
        await flushPromises()
        expect(page.find('a[href="/connect?path=%2Fwork%2Fa%20b"]').attributes('aria-label')).toBe('Open a b')
        expect(page.text()).toContain('Waits for the merge')
        await button(page as never, 'Forget it').trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect/forget')!.body).toEqual({ path: '/work/a b' })
        expect(page.text()).not.toContain('Being connected')
    })

    it('adds as today, and offers no such thing in a listed project', async () => {
        await button(await show(look('plan')), 'Add without changing it').trigger('click')
        expect(post.mock.calls[0]!.slice(0, 2)).toEqual(['/projects', { path: '/work/a b' }])
        const listed = await show(look('plan', { add: false, project: 'p' }))
        expect(button(listed, 'Add without changing it')).toBeUndefined()
    })

    it('opens no pull request while the default branch is not pushed', async () => {
        const page = await show(look('waits', { unpushed: [{ hash: 'abc1234def', title: 'Local work' }] }))
        expect(button(page, 'Open a pull request').attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('Local work')
    })

    it('asks which account, then leads to the pull request', async () => {
        const page = await show(look('waits'))
        answers['/connect/send'] = [{ error: '', url: '', accounts: ['ada', 'bob'], service: 'GitHub' }, { error: '', url: 'https://x/pr/1', service: '' }]
        await button(page, 'Open a pull request').trigger('click')
        await flushPromises()
        await button(page, 'bob').trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.body).toEqual({ path: '/work/a b', account: 'bob', commit: look('waits').branch!.commit })
        expect(primary(page)[0]!.attributes('href')).toBe('https://x/pr/1')
    })

    it('leads from a closed pull request to taking the connection back', async () => {
        answers['/connect/request'] = [{ error: '', remote: 'ours', pull: 'closed', url: 'https://x/pr/1' }]
        const page = await show(look('waits'))
        expect(page.text()).toContain('was closed without a merge')
        expect(page.text()).not.toContain('git branch -D reel/attach')
        expect(button(page, 'Take it back')).toBeDefined()
        expect(button(page, 'Open a pull request')).toBeUndefined()
    })
})

const held = (remote: string, pull: string, more: object = {}) => ({ error: '', remote, pull, url: '', ...more })

/** The window that asks before a connection is taken back. */
async function takingBack(first: Look, ...forge: unknown[]) {
    answers['/connect/request'] = forge
    const page = await show(first)
    await button(page, 'Take it back').trigger('click')
    await flushPromises()
    return page
}
const dialog = (page: Page) => page.find('[role="dialog"]')
const goes = (page: Page) => dialog(page).findAll('li').map((l) => l.text().replace(/\s+/g, ' '))
const danger = (page: Page) => page.find('[role="dialog"] .btn.danger')

describe('taking a connection back', () => {
    it.each(['waits', 'behind'] as const)('offers to add the folder while the branch %s, and says what stays', async (state) => {
        const page = await show(look(state))
        expect(page.text()).toContain('“Add without changing it” adds the folder as it is now. The branch reel/attach stays.')
        await button(page, 'Add without changing it').trigger('click')
        expect(post.mock.calls.at(-1)!.slice(0, 2)).toEqual(['/projects', { path: '/work/a b' }])
        answers['/connect/request'] = [held('ours', 'open', { url: 'https://x/pr/1' })]
        expect((await show(look(state))).text()).toContain('The branch reel/attach stays, and so does its open pull request.')
        const listed = await show(look(state, { add: false, project: 'p' }))
        expect(button(listed, 'Add without changing it')).toBeUndefined()
        expect(listed.text()).not.toContain('adds the folder as it is now')
    })

    it('names everything that goes, sends what was named, and shows the folder anew', async () => {
        const page = await takingBack(look('waits', { noted: true }), held('ours', 'open', { url: 'https://x/pr/1' }))
        expect(dialog(page).attributes('aria-label')).toBe('Take the connection of a b back?')
        expect(goes(page)).toEqual([
            'The pull request https://x/pr/1 is closed',
            'The branch reel/attach on GitHub, commit 9d20c7e',
            'The branch reel/attach in this folder, commit 9d20c7e',
            'The folder’s place under “Being connected”',
        ])
        expect(dialog(page).find('a').attributes('href')).toBe('https://x/pr/1')
        expect(dialog(page).text().replace(/\s+/g, ' ')).toContain('Your files, main and every other branch stay as they are.')
        expect(dialog(page).text()).not.toContain('no server is asked')
        expect(dialog(page).findAll('.btn.primary')).toHaveLength(0)
        // It asks again when it opens, so that what is named is what is there.
        expect(asked.filter((a) => a.path.startsWith('/connect/request'))).toHaveLength(2)
        answers['/connect/take-back'] = [{ error: '', url: '', accounts: null, service: '' }]
        answers['/connect/look'] = [look('plan')]
        await danger(page).trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect/take-back')!.body).toEqual({ path: '/work/a b', account: '', commit: '9d20c7e000', sent: true, pull: 'https://x/pr/1' })
        expect(dialog(page).exists()).toBe(false)
        expect(page.find('[role="status"]').text()).toBe('The connection was taken back. You can connect the folder again, or add it without changing it.')
        expect(steps(page)).toContain('2 What changes *')
    })

    it.each<[string, object, string]>([
        ['a folder with no origin', held('none', 'none', { noOrigin: true }), 'The folder has no remote named origin, so no server is asked.'],
        ['a branch that was never sent', held('none', 'none'), 'The branch is not on GitHub.'],
        ['a request of other work', held('none', 'unattributed', { url: 'https://x/pr/9' }), 'The branch is not on GitHub.'],
    ])('says that no server is touched for %s', async (_, forge, says) => {
        const page = await takingBack(look('waits'), forge)
        expect(goes(page)).toEqual(['The branch reel/attach in this folder, commit 9d20c7e'])
        expect(dialog(page).text()).toContain(says)
        answers['/connect/take-back'] = [{ error: '' }]
        await danger(page).trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect/take-back')!.body).toMatchObject({ sent: false, pull: '' })
    })

    it.each<[string, object, string]>([
        ['no answer', held('unknown', 'unknown', { error: 'The forge was not reached.' }), 'The forge was not reached.'],
        ['an origin on no forge', held('no_forge', 'no_forge', { error: 'origin is no repository of the forge' }), 'origin is no repository'],
        ['no account', held('unasked', 'unasked', { error: 'Sign in.' }), 'Sign in.'],
        ['a branch with a request that was not read', held('ours', 'unknown'), 'did not say'],
        ['other work on the server', held('other', 'none'), 'holds another commit'],
        ['a merged request', held('none', 'merged'), 'is merged'],
        ['an answer with no state', held('', '', { error: 'This folder is held.' }), 'This folder is held.'],
    ])('offers no press where not all is known: %s', async (_, forge, says) => {
        const page = await takingBack(look('waits'), forge)
        expect(danger(page).exists()).toBe(false)
        expect(dialog(page).text()).toContain(says)
        expect(goes(page)).toEqual([])
        // A merged connection and somebody's other work are never named for removal.
        const byHand = !says.includes('merged') && !says.includes('another commit')
        for (const command of ['git branch -D reel/attach', 'git push origin --delete reel/attach']) {
            expect(dialog(page).text().includes(command)).toBe(byHand)
        }
        expect(button(page, 'Cancel')).toBeDefined()
    })

    it.each<[string, object, string]>([
        ['no answer', held('unknown', 'unknown', { error: 'Not reached.' }), ''],
        ['a request that was not read', held('ours', 'unknown'), ''],
        ['an account to choose', held('', '', { accounts: ['ada', 'bob'], service: 'GitHub' }), ''],
        ['a reason that is said already', held('', '', { error: 'No runs here.' }), 'No runs here.'],
    ])('says that a request may stay where the forge was not heard: %s', async (_, forge, barred) => {
        answers['/connect/request'] = [forge]
        const page = await show(look('waits', { barred }))
        expect(page.text()).toContain('The branch reel/attach stays, and so does its pull request if one is open.')
    })

    it('leads out of a conflict by taking the connection back', async () => {
        expect((await show(look('behind'))).text()).toContain('If the merge conflicts, take the connection back, then connect again.')
    })

    it('says why nothing can be sent once', async () => {
        answers['/connect/request'] = [held('', '', { error: 'No runs here.' })]
        const page = await show(look('waits', { barred: 'No runs here.' }))
        expect(page.text().split('No runs here.')).toHaveLength(2)
    })

    it('has the account chosen in the window, for a folder and for a listed project', async () => {
        const which = held('', '', { accounts: ['ada', 'bob'], service: 'GitHub' })
        const page = await takingBack(look('waits'), which, which, held('ours', 'none'))
        await button(page, 'bob').trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.path).toBe('/connect/request?path=%2Fwork%2Fa%20b&account=bob')
        answers['/connect/take-back'] = [{ error: '', url: '', accounts: ['ada', 'bob'], service: 'GitHub' }, { error: '' }]
        await danger(page).trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.body).toMatchObject({ account: 'bob' })
        await button(page, 'ada').trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.path).toBe('/connect/request?path=%2Fwork%2Fa%20b&account=ada')

        post.mockClear()
        const listed = await takingBack(look('waits', { add: false, project: 'p' }), which)
        await button(listed, 'bob').trigger('click')
        expect(post.mock.calls[0]!.slice(0, 2)).toEqual(['/projects/p/account', { login: 'bob' }])
    })

    it('says why a press stopped, asks the forge again, and can be pressed again', async () => {
        const page = await takingBack(look('waits'), held('ours', 'none'))
        answers['/connect/take-back'] = [{ error: 'The branch moved.' }]
        const before = asked.length
        await danger(page).trigger('click')
        await flushPromises()
        expect(dialog(page).find('[role="alert"]').text()).toBe('The branch moved.')
        expect(asked.slice(before).map((a) => a.path.split('?')[0])).toEqual(['/connect/take-back', '/connect/request'])
        expect(danger(page).attributes('disabled')).toBeUndefined()
    })
})

const reading: Reading = {
    commit: 'b07f3aa000', files: 214, read: 58, notRead: ['src/legacy'], unsure: ['whether it is meant'],
    documents: [
        { path: '.ai/knowledge/GLOSSARY.md', text: '# Glossary\n<img src=x>\n', digest: 'g1' },
        { path: '.ai/knowledge/RULES.md', text: '# Rules and Invariants\n', digest: 'r1' },
    ],
    usd: 0, priced: false, seconds: 840, at: '2026-01-01T00:00:00Z',
}
const proposedLook = (more: Partial<Reading> = {}, rest: Partial<Look> = {}) => look('plan', { plan: bare, reading: { ...reading, ...more }, ...rest })
const steps = (page: Page) => page.findAll('.cn-steps span').map((s) => s.text() + (s.attributes('aria-current') ? ' *' : ''))

/** The documents, which stand behind the plan they go into. */
async function documents(first: Look) {
    const page = await show(first)
    await button(page, 'To the documents').trigger('click')
    return page
}

async function readCode(page: Page) {
    answers['/connect/read'] = [{ id: 't1', error: '' }]
    await button(page, 'Read the code').trigger('click')
    await flushPromises()
    socket().accept()
    socket().tell({ type: 'started' })
    await flushPromises()
}

describe('an agent that reads the code', () => {
    it('has four steps for a folder without Jig and three for one with it', async () => {
        expect(steps(await show(look('plan', { plan: bare })))).toEqual(['1 Folder', '2 What changes *', '3 Knowledge', '4 Merge'])
        expect(steps(await show(look('plan')))).toEqual(['1 Folder', '2 What changes *', '3 Merge'])
        const waiting = look('waits')
        expect(steps(await show({ ...waiting, branch: { ...waiting.branch!, bare: true } }))).toEqual(['1 Folder', '2 What changes', '3 Knowledge', '4 Merge *'])
    })

    it('is off where no agent can be started, with the reason', async () => {
        answers['/connect/look'] = [look('plan', { plan: bare })]
        const page = mount(Connect, { props: { path: '/work/a b', startable: 'This Reel has no machine.' } })
        await flushPromises()
        expect(button(page, 'Read the code').attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('This Reel has no machine.')
    })

    it('is started for this folder, and leaves the page asking before a reload', async () => {
        const page = await show(look('plan', { plan: bare }))
        await readCode(page)
        expect(asked.at(-1)).toEqual({ path: '/connect/read', body: { path: '/work/a b' } })
        expect(steps(page)).toContain('3 Knowledge *')
        expect(page.text()).toContain('The agent reads the code')
        expect(page.text()).toContain('Cost: no data until it ends')
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        expect(event.defaultPrevented).toBe(true)
        answers['/connect/look'] = [look('plan', { plan: bare })]
        await button(page, 'Stop the agent').trigger('click')
        expect(socket().closed).toBe(true)
        socket().onclose?.()
        await flushPromises()
        expect(button(page, 'Read the code').exists()).toBe(true)
    })

    it('shows what was proposed once it is ready', async () => {
        const page = await show(look('plan', { plan: bare }))
        await readCode(page)
        answers['/connect/look'] = [proposedLook()]
        socket().tell({ type: 'result', result: { ready: true } })
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        expect(page.text()).toContain('What the agent proposes')
        expect(socket().closed).toBe(true)
    })

    it.each([
        ['an agent that proposed nothing', '', 'The agent proposed nothing'],
        ['one that failed', 'The agent stopped.', 'The agent stopped.'],
    ])('says so of %s, and offers to try again or go without', async (_, why, says) => {
        const page = await show(look('plan', { plan: bare }))
        await readCode(page)
        socket().tell({ type: 'ended', why })
        await flushPromises()
        expect(page.text()).toContain(says)
        expect(button(page, 'Try again').exists()).toBe(true)
        answers['/connect'] = [look('waits')]
        await button(page, 'Connect without it').trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect')!.body).toMatchObject({ digest: 'b1', yes: [], decisions: [] })
        expect(steps(page)).toEqual(['1 Folder', '2 What changes', '3 Knowledge', '4 Merge *'])
    })
})

describe('what an agent proposed', () => {
    it('stands behind the plan, and a plan that moved is shown before a decision on it', async () => {
        const page = await show(proposedLook())
        expect(page.text()).toContain('Is added')
        expect(page.text()).not.toContain('What the agent proposes')
        await button(page, 'To the documents').trigger('click')
        await button(page, 'Accept').trigger('click')
        await page.findAll('.know-item')[1]!.trigger('click')
        await button(page, 'Accept').trigger('click')
        answers['/connect'] = [proposedLook({}, { moved: true, plan: { ...bare, digest: 'b2' } })]
        await button(page, 'Connect').trigger('click')
        await flushPromises()
        expect(page.text()).toContain('The plan changed')
        expect(page.text()).toContain('Is added')
        expect(page.findAll('button').map((b) => b.text())).not.toContain('Connect')
    })

    it('says what was read, what was not, and what is not known', async () => {
        const page = await documents(proposedLook())
        for (const said of ['It says it read 58 of 214 files at b07f3aa', 'src/legacy', 'whether it is meant', '14 min', 'Cost: no data']) expect(page.text()).toContain(said)
        expect(page.text()).not.toContain('moved on')
        expect((await documents(proposedLook({ commit: '1111111222', priced: true, usd: 1.5 }))).text()).toContain('main moved on since')
    })

    it('connects only when each document open was decided, with the digests shown', async () => {
        const page = await documents(proposedLook())
        expect(page.find('img').exists()).toBe(false)
        expect(page.find('.know-doc pre').element.textContent).toBe(reading.documents[0]!.text)
        expect(page.findAll('.know-list .status').map((s) => s.text())).toEqual(['Not decided', 'Not decided'])
        expect(primary(page)[0]!.attributes('disabled')).toBeDefined()
        expect(page.text()).toContain('2 of 2 are not decided')
        await button(page, 'Accept').trigger('click')
        expect(page.text()).toContain('1 of 2 is not decided')
        await page.findAll('.know-item')[1]!.trigger('click')
        await button(page, 'Leave out').trigger('click')
        expect(page.findAll('.know-list .status').map((s) => s.text())).toEqual(['Accept', 'Leave out'])
        answers['/connect'] = [proposedLook({}, { moved: true })]
        await primary(page)[0]!.trigger('click')
        await flushPromises()
        expect(asked.at(-1)!.body).toEqual({ path: '/work/a b', base: 'b07f3aa000', digest: 'b1', yes: [], decisions: [
            { path: '.ai/knowledge/GLOSSARY.md', digest: 'g1', accept: true },
            { path: '.ai/knowledge/RULES.md', digest: 'r1', accept: false },
        ] })
        expect(page.text()).toContain('The plan changed')
        expect(page.findAll('.know-list .status').map((s) => s.text())).toEqual(['Not decided', 'Not decided'])
    })

    it('keeps the plan within reach, with the answers given, and starts the agent anew to discuss', async () => {
        const page = await documents(proposedLook())
        await button(page, 'Accept').trigger('click')
        await button(page, 'What changes').trigger('click')
        expect(page.text()).toContain('Is added')
        expect(steps(page)).toContain('2 What changes *')
        expect(page.findAll('button').map((b) => b.text())).not.toContain('Connect without it')
        await button(page, 'To the documents').trigger('click')
        expect(page.findAll('.know-list .status')[0]!.text()).toBe('Accept')
        answers['/connect/read'] = [{ id: 't1', error: '' }]
        await button(page, 'Discuss').trigger('click')
        await flushPromises()
        socket().tell({ type: 'ended', why: '' })
        await flushPromises()
        expect(asked.at(-1)!.path).toBe('/connect/read')
        expect(page.findAll('button').map((b) => b.text())).not.toContain('Connect without it')
    })
})

describe('a folder being connected that has documents', () => {
    it('says they wait for the person', async () => {
        answers['/connect/rows'] = [{ error: '', rows: [
            { path: '/work/a', name: 'a', state: 'none', why: '', since: '', reading: true },
            { path: '/work/b', name: 'b', state: 'none', why: '', since: '', reading: false },
        ] }]
        const page = mount(BeingConnected)
        await flushPromises()
        expect(page.findAll('.status').map((s) => s.text())).toEqual(['Documents wait for you', 'No branch yet'])
    })
})
