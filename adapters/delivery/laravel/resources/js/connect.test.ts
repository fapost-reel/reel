import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import type { Look, Plan } from './connect'
import Connect from './pages/Connect.vue'
import Empty from './pages/Empty.vue'
import Projects from './pages/Projects.vue'

const post = vi.hoisted(() => vi.fn())
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post, visit: vi.fn() }, usePage: () => ({ url: '/' }),
}))
vi.mock('./socket', () => ({ frameProps: [], reload: vi.fn(), useLive: () => ref('live') }))
vi.mock('./switching', () => ({ short: (c: string) => c, useSwitching: () => ({ switching: ref(null), busy: ref(false), refusal: ref(''), press: vi.fn() }) }))
enableAutoUnmount(afterEach)

const plan: Plan = {
    jig: '1.5.0', base: 'b07f3aa000', on: 'main', branch: 'reel/attach', digest: 'd1',
    questions: [{ id: 'q1', path: '.claude/skills/x/SKILL.md', what: 'was changed', was: 'a\n', now: '<img src=x>\n', unknown: false }],
    goes: [{ path: '.ai/scripts/', count: 19 }], cleared: [], comes: ['AGENTS.md'], notes: [], mentions: [], openTasks: [],
    uncommitted: 0, unpushed: [], ownHooks: false, bare: false, added: [], changed: [], profiles: [], kept: [],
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
        ['no Jig', look('plan', { plan: bare }), 'Connect without it'],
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
        for (const part of ['the last line of the form', 'profiles: [generic, node]', '"mcpServers"', '## Run by Reel', 'package.json', '.ai/knowledge/RULES.md', '3 files']) {
            expect(text).toContain(part)
        }
        expect(text).not.toContain('stops working')
        expect(button(page, 'Add it without changing it')).toBeDefined()
        answers['/connect'] = [look('waits')]
        await primary(page)[0]!.trigger('click')
        await flushPromises()
        expect(asked.find((a) => a.path === '/connect')!.body).toEqual({ path: '/work/a b', base: 'b07f3aa000', digest: 'b1', yes: [] })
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

    it('shows both commands for a pull request that was closed', async () => {
        answers['/connect/request'] = [{ error: '', remote: 'there', pull: 'closed', url: 'https://x/pr/1' }]
        const page = await show(look('waits'))
        expect(page.text()).toContain('git branch -D reel/attach')
        expect(page.text()).toContain('git push origin --delete reel/attach')
        expect(button(page, 'Open a pull request')).toBeUndefined()
    })
})
