import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AfterMerge from './components/AfterMerge.vue'
import ProjectScripts from './components/ProjectScripts.vue'
import { line, mark, type MergeScript, type ProjectScripts as Declared } from './scripts'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
}))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.mocked(router.post).mockReset()
})

const script = (over: Partial<MergeScript>): MergeScript => ({
    moment: 'merged', path: '.reel/hooks/announce.sh', state: 'due', held: '', may: false, seq: 7, timeoutMs: 30 * 60_000,
    started: '2026-12-25T10:00:00Z', ended: null, stopping: false, note: '', output: '', ...over,
})
const now = Date.parse('2026-12-25T10:01:10Z')

describe('what a run says of its scripts', () => {
    it('counts a running one against its time and offers the stop', () => {
        const said = line(script({ state: 'running' }), now)
        expect([said.said.label, said.detail, said.actions]).toEqual(['Running', '1 min 10 s of 30', ['stop']])
    })

    it('never draws a done one green', () => {
        const said = line(script({ state: 'done', ended: '2026-12-25T10:00:02Z' }), now)
        expect(said.said.tone).toBe('plain')
        expect(said.detail).toContain('took 2 s')
    })

    it('offers a changed one the settings and no start, until the person allows again', () => {
        const held = line(script({ state: 'held', held: 'changed' }), now)
        expect([held.said.label, held.look, held.actions]).toEqual(['Not started', true, ['leave']])
        const allowed = line(script({ state: 'held', held: 'changed', may: true }), now)
        expect([allowed.look, allowed.actions]).toEqual([false, ['leave', 'run']])
    })

    it('gives an unknown one the purple mark and no automatic word', () => {
        const said = line(script({ state: 'unknown' }), now)
        expect([said.said.tone, said.actions]).toEqual(['unknown', ['leave', 'again']])
        expect(mark('unknown')?.tone).toBe('unknown')
        expect(mark('')).toBeNull()
    })

    it('lets a merge whose list cannot be taken be left', async () => {
        const problem = { moment: 'merged' as const, text: 'schema', seq: 9, left: false }
        const scripts = { problems: [problem], list: [] }
        const view = mount(AfterMerge, { props: { scripts, address: '/projects/p/runs/r', settings: '/s', clock: now } })
        expect(view.text()).toContain('Not started')
        await view.findAll('button').find((b) => b.text() === 'Leave it')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/runs/r/scripts/leave', { script: '', seq: 9 }])
        await view.setProps({ scripts: { ...scripts, problems: [{ ...problem, left: true }] } })
        expect(view.findAll('button')).toHaveLength(0)
        expect(view.text()).toContain('Left')
    })

    it('says of a row of a pull request opened that it is no merge', () => {
        const rows = (list: MergeScript[]) =>
            mount(AfterMerge, { props: { scripts: { problems: [], list }, address: '/a', settings: '/s', clock: now } })
        expect(rows([script({})]).find('h2').text()).toBe('After the merge')
        const both = rows([script({ moment: 'opened', state: 'held', held: 'old' }), script({ moment: 'opened', seq: 8 }), script({ seq: 9 })])
        expect(both.find('h2').text()).toBe('Project scripts')
        const said = both.findAll('li').map((row) => row.text())
        expect(said[0]).toContain('it was opened more than a day ago')
        expect(said[0]).not.toContain('merge')
        expect(said[1]).toContain('when it was opened, one script of a project runs at a time')
        expect(said[2]).not.toContain('opened')
    })

    it('names the state a press answers, and shows what was printed as text', async () => {
        const failed = script({ state: 'failed', note: 'exited 22', ended: '2026-12-25T10:00:02Z', output: '<img src=x>' })
        const view = mount(AfterMerge, { props: { scripts: { problems: [], list: [failed] }, address: '/projects/p/runs/r', settings: '/s', clock: now } })
        expect(view.find('pre').text()).toBe('<img src=x>')
        expect(view.find('pre img').exists()).toBe(false)
        await view.findAll('button').find((b) => b.text() === 'Run again')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/runs/r/scripts/run', { script: failed.path, seq: 7 }])
    })
})

const declared = (over: Partial<Declared>): Declared => ({
    found: true, problem: '', digest: 'd1', allowed: false, allowedAt: null,
    scripts: [
        { moment: 'merged', path: '.reel/hooks/announce.sh', timeoutMs: 600_000, ask: false },
        { moment: 'merged', path: '.reel/hooks/deploy.sh', timeoutMs: 1_800_000, ask: true },
    ],
    files: [{ path: '.reel/hooks/announce.sh', text: 'echo announce' }, { path: '.reel/hooks/deploy.sh', text: 'echo deploy' }, { path: '.reel/hooks/lib.sh', text: 'echo lib' }],
    ...over,
})

async function shown(scripts: Declared | null, standing = !!scripts?.allowed, error = '') {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({ scripts, standing, error }) })))
    const view = mount(ProjectScripts, { props: { address: '/projects/p' } })
    await flushPromises()
    return view
}

describe('the settings of the scripts', () => {
    it('shows every file before the yes, which names the text that was shown', async () => {
        const view = await shown(declared({}))
        expect(view.text()).toContain('after a merge, asks you first')
        expect(view.text()).toContain('up to 30 min')
        expect(view.text()).toContain('.reel/hooks/lib.sh')
        expect(view.text()).toContain('They run with your rights')
        expect(view.findAll('pre').map((p) => p.text())).toEqual(['echo announce'])
        await view.findAll('button').find((b) => b.text() === 'Allow these scripts')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/settings/scripts/allow', { digest: 'd1' }])
    })

    it('says of each listed script at which moment it runs, one under both twice', async () => {
        const view = await shown(declared({ scripts: [
            { moment: 'merged', path: '.reel/hooks/announce.sh', timeoutMs: 600_000, ask: false },
            { moment: 'opened', path: '.reel/hooks/announce.sh', timeoutMs: 600_000, ask: false },
        ] }))
        const said = view.findAll('.script-row').map((row) => row.text())
        expect(said[0]).toContain('after a merge')
        expect(said[1]).toContain('when a pull request is opened')
        // Each row opens its own text.
        expect(view.findAll('pre')).toHaveLength(1)
    })

    it('says since when allowed ones run, and offers to turn them off', async () => {
        const view = await shown(declared({ allowed: true, allowedAt: '2026-12-24T21:40:00' }))
        expect(view.text()).toContain('Allowed on 24 December, 21:40. What is opened or merged since then runs them.')
        expect(view.findAll('button').map((b) => b.text())).toContain('Turn off')
        expect(view.find('pre').exists()).toBe(false)
    })

    it.each([
        ['a changed text', declared({}), ''],
        ['a list that cannot be taken', declared({ problem: 'schema', scripts: [], files: [] }), ''],
        ['no list', declared({ found: false, scripts: [], files: [] }), ''],
        ['a branch that cannot be read', null, 'no network'],
    ])('offers to turn off an earlier yes beside %s', async (_, scripts, error) => {
        const view = await shown(scripts, true, error)
        expect(view.text()).toContain('An earlier text is still allowed')
        await view.findAll('button').find((b) => b.text() === 'Turn off')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0][0]).toBe('/projects/p/settings/scripts/off')
        expect((await shown(scripts, false, error)).text()).not.toContain('Turn off')
    })

    it('says what to commit when there is no list', async () => {
        const view = await shown(declared({ found: false, scripts: [], files: [] }))
        expect(view.text()).toContain('None. To run a script once a pull request is opened or merged, commit .reel/hooks.yaml and the script in .reel/hooks/.')
    })
})
