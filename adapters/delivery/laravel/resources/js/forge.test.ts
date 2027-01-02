import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, ref, type Component } from 'vue'
import AppLayout from './components/AppLayout.vue'
import Artifact from './components/Artifact.vue'
import MergeAsk from './components/MergeAsk.vue'
import NodeInputs from './components/NodeInputs.vue'
import NodePanel from './components/NodePanel.vue'
import OutsidePanel from './components/OutsidePanel.vue'
import ProjectScripts from './components/ProjectScripts.vue'
import RouteTable from './components/RouteTable.vue'
import RunTask from './components/RunTask.vue'
import SendPreview from './components/SendPreview.vue'
import SentDecisions from './components/SentDecisions.vue'
import TeamChangeState from './components/TeamChangeState.vue'
import TeamPreview from './components/TeamPreview.vue'
import TeamSettings from './components/TeamSettings.vue'
import TopBar from './components/TopBar.vue'
import { forgeKey, forgeWords } from './forge'
import answered from './knowledge.fixture.json?raw'
import Knowledge from './pages/Knowledge.vue'
import NewTask from './pages/NewTask.vue'
import Settings from './pages/Settings.vue'
import type { Forge } from './types'

const server = vi.hoisted(() => ({ ask: vi.fn() }))
vi.mock('./socket', () => ({ frameProps: [], reload: vi.fn(), choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('./actions', async (original) => ({
    ...(await original<typeof import('./actions')>()),
    ask: server.ask,
    // Whatever is sent stays on its way.
    useAction: () => {
        const busy = ref(false)
        return { busy, refusal: ref(''), post: () => (busy.value = true) }
    },
}))
vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' }, router: { post: vi.fn(), visit: vi.fn() }, usePage: () => ({ url: '/' }) }))
enableAutoUnmount(afterEach)
beforeEach(() => {
    sessionStorage.clear()
    // The knowledge page opens at the decisions, which these words are about.
    localStorage.setItem('reel.knowledge.deciding', 'yes')
})

const gitlab: Forge = { service: 'GitLab', request: 'merge request', tool: 'glab' }
const url = 'https://gitlab.example/g/p/-/merge_requests/7'
const frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'free' as const, suspended: '', reach: 'pull_request' as const },
    runs: [], now: '2026-12-24T09:05:00Z',
}

/** Mounts with the words of a forge, as the layout of a project's page hands them down; null hands down none. */
async function show(component: Component, props: Record<string, unknown>, forge: Forge | null = gitlab) {
    const provide = forge ? { [forgeKey as symbol]: computed(() => forgeWords(forge)) } : {}
    const page = mount(component, { props, global: { provide } })
    await flushPromises()
    return page
}
function speaks(text: string, ...said: string[]) {
    for (const words of said) expect(text).toContain(words)
    expect(text).not.toMatch(/pull[ _]request|github|\bgh\b/i)
}

const preview = { error: '', repository: 'gitlab.example/g/p', account: 'ada', branch: 'task/a', base: 'main', title: '', body: '', changes: [], leftOut: [], digest: 'd', to: 'branch' }
const asked = { commit: 'c'.repeat(40), number: 7, url, version: { known: true, file: '', old: '', new: '' }, updated: false }
const pull = { url, number: 7, branch: 'task/a', commit: 'c'.repeat(40), local: false, leftOut: [], version: asked.version }
const artifact = (more: object) => ({ id: 'a', kind: 'pull_request', digest: 'd'.repeat(64), size: 1, text: '', error: '', truncated: false, binary: false, gone: false, pull: null, ...more })
const outside = { name: 'team-review', signal: 'person', wait: 0, span: null }
const executor = { runtime: 'reel', provider: '', model: '' }
const change = (state: string, more: object = {}) => ({ state, underWay: false, reason: '', url, number: 7, branch: 'task/a', level: 'merge', keys: [], command: '', at: frame.now, ...more })
const set = (state: string, more: object = {}) => ({ ...change(state), id: 's', changedAt: frame.now, decisions: [], ...more })
const team = { state: 'read', reason: '', commit: 'c', holds: '', askBase: true, rows: [], template: 'task/{id}', carry: [], fullRun: 'local', found: [], editable: true, why: '' }

describe('a project on GitLab', () => {
    it('says what the autopilot without stops merges only where it merges', async () => {
        server.ask.mockReset().mockResolvedValue({ logins: [], service: 'GitLab', signIn: '', error: '', scripts: null, standing: false })
        const own = { parallel: 1, checksWait: 30, account: '' }
        for (const [position, reach, shown] of [['free', 'merge', true], ['free', 'pull_request', false], ['stops', 'merge', false]] as const) {
            const autopilot = { position, suspended: '', reach }
            const page = await show(Settings, { ...frame, autopilot, forge: gitlab, own, team }, null)
            expect(page.text().includes('Without stops, Reel merges once the checks'), position + ' ' + reach).toBe(shown)
        }
    })

    it.each<[string, Component, Record<string, unknown>, unknown, string[]]>([
        ['what would be sent', SendPreview, { address: '/r', busy: false }, preview, ['Merge request', 'sent to GitLab.']],
        ['the question of a merge', MergeAsk, { asked, busy: false }, null, ['Merge request', '!7 on GitLab']],
        ['the artifact of a merge request', Artifact, { artifact: artifact({ pull }) }, null, ['merge request', 'Merge request', '!7 on GitLab']],
        ['a branch with none', Artifact, { artifact: artifact({ pull: { ...pull, number: 0 } }) }, null, ['No merge request was opened. The branch is on GitLab.']],
        ['the inputs of a node', NodeInputs, { node: { inputs: [artifact({})], attempts: [], executor, instructionVersion: 'v' }, baseCommit: 'c' }, null, ['merge request']],
        ['a stage outside that never began', RouteTable, { stages: [], outside: [outside], completed: true, clock: 0 }, null, ['no merge request was opened']],
        ['the panel of a stage outside', OutsidePanel, { stage: outside, clock: 0, busy: false }, null, ['once the run has opened its merge request']],
        ['a stage not started', NodePanel, { node: null, stage: { name: 'ship', reads: ['report', 'pull_request'], writes: 'pull_request', executor }, baseCommit: 'c' }, null, ['report, merge request', 'merge request']],
        [
            'a held merge', NodePanel,
            { node: { id: 'n', stage: 'ship', status: 'completed', inputs: [], attempts: [], executor, instructionVersion: 'v', output: artifact({ pull }) }, run: { reach: 'merge', held: true, status: 'completed' }, baseCommit: 'c' },
            null, ['Asking GitLab how the merge request stands.'],
        ],
        ['a change left open', TeamChangeState, { change: change('opened'), retry: false, busy: false }, null, ['The merge request is left open', 'Merge request !7']],
        ['a change that waits', TeamChangeState, { change: change('waiting', { url: '' }), retry: false, busy: false }, null, ['checks of the merge request', 'Merge request !7']],
        ['a pushed change', TeamChangeState, { change: change('pushed', { number: 0, url: '' }), retry: false, busy: false }, null, ['No merge request was opened']],
        ['decisions left open', SentDecisions, { set: set('opened'), now: frame.now }, null, ['The merge request is left open', 'Merge request !7']],
        ['decisions that wait', SentDecisions, { set: set('waiting', { url: '' }), now: frame.now }, null, ['checks of the merge request', 'Merge request !7']],
        ['pushed decisions', SentDecisions, { set: set('pushed', { number: 0, url: '' }), now: frame.now }, null, ['No merge request was opened']],
        [
            'the scripts after a merge', ProjectScripts, { address: '/p' },
            { error: '', standing: false, scripts: { found: true, problem: '', digest: 'd', allowed: false, allowedAt: null, scripts: [], files: [] } },
            ["a run's merge request is opened or merged", 'glab and ssh'],
        ],
        ['a preview for a branch', TeamPreview, { preview: { old: '', new: '', created: true, level: 'branch', paths: [] } }, null, ['to GitLab and opens no merge request.']],
        ['a preview to be left', TeamPreview, { preview: { old: '', new: '', created: true, level: 'pull_request', paths: [] } }, null, ['opens a merge request and leaves it']],
        ['a preview to be merged', TeamPreview, { preview: { old: '', new: '', created: true, level: 'merge', paths: [] } }, null, ['opens a merge request and merges it']],
        ['a preview that saw no check', TeamPreview, { preview: { old: '', new: '', created: false, level: 'merge', paths: [], ci: { seen: 'none', looked: 2, why: '' } } }, null, ['no check on the last 2 merge requests', 'leaves the merge request of a run open']],
        ['a preview that knows of no CI', TeamPreview, { preview: { old: '', new: '', created: false, level: 'merge', paths: [], ci: { seen: 'unknown', looked: 0, why: 'x' } } }, null, ["this project's merge requests"]],
        ['the level in the header', TopBar, { frame, connection: 'live', list: false }, null, ['up to Merge request']],
    ])('says so in %s', async (_name, component, props, got, said) => {
        server.ask.mockReset().mockResolvedValue(got)
        speaks((await show(component, props)).text(), ...said)
    })

    it('says so while the team file is read for a change', async () => {
        server.ask.mockReset().mockReturnValue(new Promise(() => {}))
        const page = await show(TeamSettings, { team: { ...team, state: 'absent' }, base: '', change: null, address: '/p', level: 'merge' })
        await page.find('form').trigger('submit')
        await flushPromises()
        speaks(page.text(), 'Reel asks git and GitLab')
    })

    it('says so while a run of a task starts', async () => {
        server.ask.mockReset().mockResolvedValue({ tasks: [{ id: 'a', title: 'A', class: 'T1', status: 'ready', why: '' }], error: '', dir: '/d', account: 'ada' })
        const page = await show(RunTask, { project: frame.project })
        await page.find('button').trigger('click')
        await flushPromises()
        await page.find('button.task').trigger('click')
        speaks(page.text(), 'Reel asks git and GitLab first')
    })

    // A page stands above the layout, so it has the words from its own prop, and the layout hands them down.
    it('says so on the New task page', async () => {
        server.ask.mockReset().mockResolvedValue(null)
        const routes = { error: '', classes: [{ class: 'T1', stages: [{ name: 'analyze', writes: 'report', executor }] }] }
        const queued = { id: 'a', class: 'T1', why: '', run: '', taken: false }
        const page = await show(NewTask, { ...frame, forge: gitlab, routes, queued, startable: '' }, null)
        speaks(page.text(), 'goes as far as Merge request, without asking you.')
        await page.findAll('button').find((b) => b.text() === 'Create and start')!.trigger('click')
        speaks(page.text(), 'Starting. Reel asks git and GitLab first')
    })

    it('says so in Settings, also of a base that could not be asked', async () => {
        server.ask.mockReset().mockImplementation(async (path: string) => {
            if (path.endsWith('/base')) throw new Error('gone')
            return path.endsWith('/accounts') ? { logins: ['ada'], service: 'GitLab', signIn: 'glab auth login', error: '' } : { error: '', scripts: null, standing: false }
        })
        const page = await show(Settings, { ...frame, forge: gitlab, own: { parallel: 1, checksWait: 30, account: '' }, team }, null)
        speaks(page.text(), 'the default branch on GitLab', "How long a merge request's checks")
        await page.find('#set-level').trigger('click')
        const offered = page.findAll('[role="option"]').map((o) => o.text())
        expect(offered).toContain('Merge request')
        speaks(offered.join(' '))
    })

    const reading = JSON.parse(answered).documents
    const knowledge = async (read: object, sent: object | null = null) => {
        server.ask.mockReset().mockResolvedValue({ ...reading, ...read })
        return show(Knowledge, { ...frame, forge: gitlab, set: sent }, null)
    }
    const mark = (page: Awaited<ReturnType<typeof knowledge>>) => page.find('.know-choose button').trigger('click')

    it.each([
        ['pull_request', 'One merge request, you merge it.'],
        ['branch', 'One branch on GitLab, no merge request.'],
        ['merge', 'One merge request, merged once checks pass.'],
    ])('says what a sending at the level %s does', async (level, said) => {
        const page = await knowledge({ level })
        await mark(page)
        speaks(page.find('.know-send').text(), said)
    })

    it('says so of a silent forge', async () => {
        const page = await knowledge({ stale: true, why: '' })
        speaks(page.text(), 'GitLab did not answer. This is the main branch')
        speaks(page.find('.know-send').text(), 'GitLab did not answer.')
    })

    it('says so of a forge that falls silent', async () => {
        const page = await knowledge({})
        server.ask.mockResolvedValue({ ...reading, stale: true })
        window.dispatchEvent(new Event('focus'))
        vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000)
        window.dispatchEvent(new Event('focus'))
        await flushPromises()
        vi.restoreAllMocks()
        speaks(page.text(), 'GitLab did not answer. The page is as it was read before')
    })

    it('says so of documents an earlier set holds', async () => {
        const doc = reading.docs[0]
        const held = { set: 's', verdict: 'accept', state: 'opened', underWay: true, reason: '', url, number: 7, branch: 'b' }
        const page = await knowledge({ underWay: true, docs: [{ ...doc, held }] })
        speaks(page.text(), 'in force once the merge request is merged', 'You can send more once Reel has sent the last decisions.')
        const waiting = { ...JSON.parse(answered).set, state: 'waiting', underWay: true }
        speaks((await knowledge({ underWay: true }, waiting)).find('.know-send').text(), 'You can send more once Reel has merged this merge request.')
        server.ask.mockResolvedValue({ ...reading, docs: [{ ...doc, held: { ...held, underWay: false } }] })
        speaks((await knowledge({ docs: [{ ...doc, held: { ...held, underWay: false } }] })).text(), 'Merge request !7')
    })

    it('says which forge of an origin it could not read', async () => {
        const forge = { service: 'origin', request: 'pull request', tool: '' }
        server.ask.mockReset().mockResolvedValue({ ...reading, stale: true, why: '' })
        const page = await show(Knowledge, { ...frame, forge, set: null }, null)
        expect(page.text()).toContain('Origin did not answer.')
        expect(forgeWords(forge)).toMatchObject({ service: 'origin', Request: 'Pull request', tool: 'gh' })
    })
})

describe('the words', () => {
    it('are those of GitHub where the server names no forge', async () => {
        const page = await show(MergeAsk, { asked, busy: false }, null)
        expect(page.text()).toContain('Pull request')
        expect(page.text()).toContain('#7 on GitHub')
    })

    it('have the sign before the number of a request: no component writes one of its own', () => {
        const sources = import.meta.glob<string>(['./components/*.vue', './pages/*.vue'], { query: '?raw', import: 'default', eager: true })
        expect(Object.entries(sources).filter(([, text]) => /#\{\{|#' \+/.test(text)).map(([file]) => file)).toEqual([])
    })

    it('follow a changed prop of the layout', async () => {
        server.ask.mockReset().mockResolvedValue(null)
        const page = mount(AppLayout, { props: { frame: { ...frame, forge: gitlab }, connection: 'live' } })
        expect(page.find('.reaches').text()).toBe('up to Merge request')
        await page.setProps({ frame: { ...frame, forge: undefined } })
        expect(page.find('.reaches').text()).toBe('up to Pull request')
    })
})
