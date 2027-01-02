import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Dock from './components/Dock.vue'
import MergeAsk from './components/MergeAsk.vue'
import NodePanel from './components/NodePanel.vue'
import type { Node, Preview, Run, Waiting } from './types'

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

const preview: Preview = {
    base: 'main', error: '', repository: 'github.com/o/n', account: 'ada', branch: 'reel/a-1', title: '<img src=x onerror=alert(1)>',
    body: '<script>alert(2)</script>', changes: [{ path: 'a.go', added: 1, removed: 0, lines: '@@ -0,0 +1 @@\n+x\n', unshown: '', leavable: false, unrelated: false }], leftOut: ['coverage.out'], digest: 'a'.repeat(64), to: 'pull_request',
}
const waiting: Waiting = {
    need: 'send', reason: 'send', stage: 'ship', node: 'n5', stop: 40, raised: '', higher: false, questions: [], error: '',
}
let answers: Preview[]
const fetched = vi.fn(async (_path: string, _init?: RequestInit) => ({ ok: true, json: async () => answers.shift() }))

async function dock(...got: Preview[]) {
    answers = got
    fetched.mockClear()
    vi.stubGlobal('fetch', fetched)
    const page = mount(Dock, { props: { waiting, runClass: 'T1', busy: false, address: '/projects/p/runs/r' } })
    return page
}
const button = (page: Awaited<ReturnType<typeof dock>>, text: string) => page.findAll('button').find((b) => b.text() === text)!

describe('the stop before ship', () => {
    it('shows what goes out as text, and sends the digest of what it shows', async () => {
        const page = await dock(preview)
        expect(page.text()).toContain('Reading what would be sent')
        expect(button(page, 'Send').attributes('disabled')).toBeDefined()
        await flushPromises()
        expect(fetched.mock.calls[0][0]).toBe('/projects/p/runs/r/preview')
        for (const text of ['github.com/o/n', 'main', 'ada', 'reel/a-1', preview.title, preview.body, 'a.go', 'coverage.out']) expect(page.text()).toContain(text)
        expect(page.find('img').exists()).toBe(false)
        expect(page.find('script').exists()).toBe(false)
        await button(page, 'Send').trigger('click')
        expect(page.emitted('act')).toEqual([['send', { node: 'n5', stop: 40, digest: preview.digest, merge: false }]])
    })

    it('says that the yes is to the merge too, and sends that with it', async () => {
        const page = await dock({ ...preview, merges: true })
        await flushPromises()
        expect(button(page, 'Send')).toBeUndefined()
        expect(page.text()).toContain('Reel merges it once its checks pass. If the commit changes, or the version is raised, you are asked again.')
        await button(page, 'Send and merge').trigger('click')
        expect(page.emitted('act')).toEqual([['send', { node: 'n5', stop: 40, digest: preview.digest, merge: true }]])
    })

    it('says before the press that a conflict is resolved into the same request, and that the merge is asked', async () => {
        const page = await dock({ ...preview, resolves: true })
        await flushPromises()
        expect(page.text()).toContain('If the pull request conflicts with the default branch, Reel has an agent resolve it and sends the result into the same pull request, at most twice in a row. It asks you before the merge of it.')
        const both = await dock({ ...preview, merges: true, resolves: true })
        await flushPromises()
        expect(both.text()).toContain('Reel merges it once its checks pass.')
        expect(both.text()).toContain('It asks you before the merge of it.')
        const neither = await dock(preview)
        await flushPromises()
        expect(neither.text()).not.toContain('conflicts with the default branch')
    })

    it('says of a run that resolves a conflict that the commit goes into the request that is open', async () => {
        const open = await dock({ ...preview, resolving: true, title: '', body: '' })
        await flushPromises()
        expect(open.text()).toContain('The commit goes into the pull request that is open already.')
        expect(open.text()).not.toContain('None will be opened')
        const branch = await dock({ ...preview, resolving: true, to: 'branch', title: '', body: '' })
        await flushPromises()
        expect(branch.text()).toContain('Nothing is sent: a resolution goes only into the pull request that is open.')
        const local = await dock({ ...preview, resolving: true, to: 'commit', title: '', body: '' })
        await flushPromises()
        expect(local.text()).toContain('Nothing is sent')
        expect(local.text()).not.toContain('open already')
    })

    it('says why it cannot be shown, offers to try again and keeps Send inactive', async () => {
        const page = await dock({ ...preview, error: 'GitHub does not answer.', digest: '' }, { ...preview, title: '', body: '' })
        await flushPromises()
        expect(page.text()).toContain('GitHub does not answer.')
        expect(button(page, 'Send').attributes('disabled')).toBeDefined()
        await button(page, 'Try again').trigger('click')
        await flushPromises()
        expect(page.text()).toContain('None will be opened')
        expect(button(page, 'Send').attributes('disabled')).toBeUndefined()
        await button(page, 'Cancel the run').trigger('click')
        expect(page.emitted('act')).toBeUndefined()
        await button(page, 'Cancel the run').trigger('click')
        expect(page.emitted('act')).toEqual([['cancel', { node: 'n5', stop: 40 }]])
    })

    it('says that nothing is sent when the level was lowered to a commit', async () => {
        const page = await dock({ ...preview, to: 'commit', title: '', body: '', repository: '', account: '' })
        await flushPromises()
        expect(page.text()).toContain('Nothing is sent')
        expect(page.text()).not.toContain('GitHub')
    })

    it('reads it once for a stop, and anew for another', async () => {
        const page = await dock(preview, preview)
        await flushPromises()
        await page.setProps({ waiting: { ...waiting } })
        expect(fetched).toHaveBeenCalledTimes(1)
        await page.setProps({ waiting: { ...waiting, stop: 41 } })
        await flushPromises()
        expect(fetched).toHaveBeenCalledTimes(2)
    })
})

describe('a person writes the text of a pull request', () => {
    const own = 'b'.repeat(64)
    const reels: Preview = { ...preview, title: 'Add the thing', body: 'Reel says.', words: { title: 'Add the thing', text: 'Reel says.' }, own, reworded: false }
    const mine: Preview = { ...reels, title: '<b>Mine</b>', body: 'My text.', words: { title: '<b>Mine</b>', text: 'My text.' }, reworded: true, digest: 'c'.repeat(64) }
    const sent = () => fetched.mock.calls.slice(1).map((call) => [call[0], JSON.parse(call[1]!.body as string)])

    it('edits, saves and shows, and only the yes after sends', async () => {
        const page = await dock(reels, mine)
        await flushPromises()
        await button(page, 'Edit the text').trigger('click')
        expect(page.find('input').element.value).toBe('Add the thing')
        expect(page.find('textarea').element.value).toBe('Reel says.')
        // What is being written is not what a yes would send.
        expect(button(page, 'Send').attributes('disabled')).toBeDefined()
        await page.find('input').setValue('<b>Mine</b>')
        await page.find('textarea').setValue('My text.')
        await button(page, 'Save and show').trigger('click')
        await flushPromises()
        expect(sent()).toEqual([['/projects/p/runs/r/wording', { node: 'n5', stop: 40, title: '<b>Mine</b>', text: 'My text.', over: own }]])
        expect(page.find('textarea').exists()).toBe(false)
        expect(page.text()).toContain('<b>Mine</b>')
        expect(page.find('.send-preview b').exists()).toBe(false)
        expect(page.emitted('act')).toBeUndefined()
        await button(page, 'Send').trigger('click')
        expect(page.emitted('act')).toEqual([['send', { node: 'n5', stop: 40, digest: mine.digest, merge: false }]])
    })

    it('keeps what was typed when it is not saved, and can drop it', async () => {
        const page = await dock(reels, { ...reels, error: 'Nothing was saved. A key is in it.', digest: '' })
        await flushPromises()
        await button(page, 'Edit the text').trigger('click')
        await page.find('textarea').setValue('A secret.')
        await button(page, 'Save and show').trigger('click')
        await flushPromises()
        expect(page.text()).toContain('A key is in it.')
        expect(page.find('textarea').element.value).toBe('A secret.')
        await button(page, 'Discard the edit').trigger('click')
        expect(page.find('textarea').exists()).toBe(false)
        expect(page.text()).toContain('Reel says.')
        expect(button(page, 'Send').attributes('disabled')).toBeUndefined()
    })

    it('goes back to the text of Reel', async () => {
        const page = await dock(mine, reels)
        await flushPromises()
        await button(page, "Use Reel's text").trigger('click')
        await flushPromises()
        expect(sent()).toEqual([['/projects/p/runs/r/wording', { node: 'n5', stop: 40, own: true }]])
        expect(page.text()).toContain('Reel says.')
        expect(button(page, "Use Reel's text")).toBeUndefined()
    })

    it('says when what was written did not fit what Reel says now', async () => {
        const page = await dock(reels, { ...reels, body: 'Reel says more.' })
        await flushPromises()
        await button(page, 'Edit the text').trigger('click')
        await button(page, 'Save and show').trigger('click')
        await flushPromises()
        expect(page.text()).toContain('Reel says more.')
        expect(page.text()).toContain('Reel shows its own text')
    })

    it('offers no edit where no pull request is opened', async () => {
        const page = await dock({ ...reels, title: '', body: '' })
        await flushPromises()
        expect(button(page, 'Edit the text')).toBeUndefined()
    })
})

describe('the ship node of a run that merges', () => {
    const at = (seconds: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, seconds)).toISOString()
    const node = {
        id: 'n5', stage: 'ship', status: 'completed', from: '', inputs: [], attempts: [], sums: [],
        output: { id: 'a', kind: 'pull_request', digest: '0123456789', size: 1, text: '', error: '', truncated: false, binary: false, gone: false,
            pull: { url: 'https://github.com/o/n/pull/7', number: 7, branch: 'b', commit: 'c', local: false, leftOut: [],
                version: { known: true, file: '', old: '', new: '' } } },
    } as unknown as Node
    const run = { reach: 'merge', mode: 'free', status: 'completed', mergeSince: at(0), allowed: false, asked: null, merge: null, readAt: at(0) } as unknown as Run
    const show = (over: Partial<Run>, version = node.output!.pull!.version) =>
        mount(NodePanel, { props: {
            node: { ...node, output: { ...node.output!, pull: { ...node.output!.pull!, version } } },
            baseCommit: 'abc', run: { ...run, ...over }, clock: Date.parse(at(95)),
        } })

    it('says how long it has waited, and how it ended, with nothing green', () => {
        expect(show({}).text()).toContain('Waiting for the checks to merge, 1m 35s')
        const merged = show({ merge: { merged: true, reason: '', left: 0 } })
        expect(merged.find('.merge').text()).toBe('Merged')
        expect(merged.html()).not.toContain('tone-ok')
        expect(show({ merge: { merged: false, reason: 'a check failed', left: 41 } }).text()).toContain('Not merged: a check failed')
        expect(show({ reach: 'pull_request' }).find('.merge').exists()).toBe(false)
        // A merge by somebody else is said at any level, and so is a pull request that will not be merged.
        expect(show({ reach: 'pull_request', merge: { merged: true, reason: '', left: 0 } }).find('.merge').text()).toBe('Merged')
        const closed = show({ reach: 'pull_request', merge: { merged: false, reason: 'the pull request was closed', left: 0 } })
        expect(closed.find('.merge').text()).toBe('Not merged: the pull request was closed')
        expect(closed.text()).not.toContain('Check again')
    })

    it('names what did not run here of a merge nobody was asked about, and claims nothing of CI', () => {
        const said = show({ unchecked: ['go: tests (go test)', 'Reel ran none of its own'], merge: { merged: true, reason: '', left: 0 } }).text()
        expect(said).toContain('go: tests (go test)')
        expect(said).toContain('Reel does not know whether CI ran all of it.')
        expect(show({ merge: { merged: true, reason: '', left: 0 } }).text()).not.toContain('Not run here')
    })

    it('looks again at one that was left open, and names the end it shows', async () => {
        const left = show({ merge: { merged: false, reason: 'a check failed', left: 41 } })
        const button = left.findAll('button').find((b) => b.text() === 'Check again')!
        expect(left.text()).toContain('as long as the branch holds the commit Reel sent or made')
        await button.trigger('click')
        expect(left.emitted('again')).toEqual([[41]])
        await left.setProps({ busy: true })
        expect(button.attributes('disabled')).toBeDefined()
        for (const over of [{}, { merge: { merged: true, reason: '', left: 0 } }] as Partial<Run>[]) expect(show(over).text()).not.toContain('Check again')
    })

    it('promises the question to an autopilot run whose pull request holds the merge', () => {
        for (const version of [{ known: true, file: 'VERSION', old: '1', new: '2' }, { known: false, file: '', old: '', new: '' }]) {
            expect(show({}, version).find('.merge').text()).toBe('Waiting for the checks, 1m 35s. Then it asks you before the merge.')
            expect(show({ allowed: true }, version).find('.merge').text()).toBe('Waiting for the checks to merge, 1m 35s')
        }
    })

    it('promises the question to an autopilot run whose work Reel did not check itself', () => {
        const own = { known: true, ran: false, without: null }
        // Without stops nobody is asked about it.
        expect(show({ own, mode: 'free' }).find('.merge').text()).toBe('Waiting for the checks to merge, 1m 35s')
        expect(show({ own, mode: 'stop' }).find('.merge').text()).toBe('Waiting for the checks, 1m 35s. Then it asks you before the merge.')
        expect(show({ own, mode: 'stop', allowed: true }).find('.merge').text()).toBe('Waiting for the checks to merge, 1m 35s')
        const asked = { commit: 'c', number: 7, url: 'https://github.com/o/n/pull/7', version: { known: true, file: '', old: '', new: '' }, updated: false }
        expect(show({ own, mode: 'stop', asked }).find('.merge').text()).toBe('The checks on GitHub passed, but Reel ran none of its own. It waits for your answer before the merge.')
    })

    it('runs no time while the person is waited for, and says what comes before and after their yes', () => {
        const manual = show({ mode: 'manual' })
        expect(manual.find('.merge').text()).toBe('Waiting for the checks, 1m 35s. Then it asks you before the merge.')
        const asked = show({ mode: 'manual', asked: { commit: 'c', number: 7, url: 'https://github.com/o/n/pull/7', version: { known: true, file: '', old: '', new: '' }, updated: false } })
        expect(asked.find('.merge').text()).toBe('The checks passed. It waits for your answer before the merge.')
        expect(show({ mode: 'manual', allowed: true }).find('.merge').text()).toBe('Waiting for the checks to merge, 1m 35s')
        // One yes to a small fix was to the merge too.
        expect(show({ mode: 'manual', oneYes: true }).find('.merge').text()).toBe('Waiting for the checks to merge, 1m 35s')
    })
})

describe('the question about a merge', () => {
    const asked = { commit: 'c'.repeat(40), number: 7, url: 'https://github.com/o/n/pull/7', version: { known: true, file: '', old: '', new: '' } }

    it('says that the branch was brought up to date, and names the new commit', async () => {
        const page = mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: true } } })
        expect(page.text()).toContain('The branch had fallen behind, so Reel merged the default branch into it.')
        await page.findAll('button')[0].trigger('click')
        expect(page.emitted('answer')).toEqual([[{ commit: asked.commit, merge: true }]])
        expect(mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: false } } }).text()).not.toContain('fallen behind')
    })

    it('says that the request conflicted and what was kept of each file, as text', () => {
        const kept = ['- a.go | its <img src=x> line | the task’s line']
        const page = mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: false, conflict: true, kept } } })
        expect(page.text()).toContain('This pull request conflicted with the default branch, and an agent resolved it. Another agent read the result.')
        expect(page.text()).toContain('What is left in each file, first of the default branch, then of this task:')
        expect(page.text()).toContain(kept[0].slice(2))
        expect(page.find('img').exists()).toBe(false)
        const unread = mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: false, conflict: true, kept: [] } } })
        expect(unread.text()).toContain('an agent resolved it')
        expect(unread.text()).toContain('What is left in each file: no data')
        expect(mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: false } } }).text()).not.toContain('resolved')
    })

    it('says of what was left to CI that nobody checked the tests of macOS alone where CI has no macOS', () => {
        const text = (left?: string[]) => mount(MergeAsk, { props: { busy: false, asked: { ...asked, updated: false, left } } }).text()
        expect(text(['go: tests (go test)'])).toContain('If CI does not run on macOS, nobody checked the tests that are for macOS alone.')
        expect(text()).not.toContain('macOS')
    })
})
