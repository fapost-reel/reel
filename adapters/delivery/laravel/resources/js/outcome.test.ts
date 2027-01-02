import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { computed } from 'vue'
import Dock from './components/Dock.vue'
import SidePanel from './components/SidePanel.vue'
import { forgeKey, forgeWords } from './forge'
import { minutes } from './format'
import type { Intervention, Outcome, Sent, Waiting } from './types'

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

const at = '2026-12-25T14:20:00Z'
const waiting: Waiting = { need: 'unknown', reason: 'unknown', stage: 'implement', node: 'n2', stop: 7, raised: '', higher: false, questions: [], error: '' }
const step: Outcome = { error: '', process: 'ended', files: 'different', sent: null }
const branch = 'task/add-csv-export'
const sent = (over: Partial<Sent> = {}): Outcome => ({
    error: '', process: '', files: '',
    sent: { branch, local: 'none', remote: 'ours', pull: 'open', number: 84, url: 'https://github.com/o/n/pull/84', ...over },
})

let answers: Outcome[]
const fetched = vi.fn(async (_path: string) => ({ ok: true, json: async () => answers.shift() }))
const words = (service: string, request: string) => ({ [forgeKey as symbol]: computed(() => forgeWords({ service, request, tool: '' })) })

async function dock(got: Outcome[], over: Partial<Waiting> = {}, provide = {}) {
    answers = got
    fetched.mockClear()
    vi.stubGlobal('fetch', fetched)
    const page = mount(Dock, { props: { waiting: { ...waiting, ...over }, runClass: 'T1', busy: false, address: '/projects/p/runs/r' }, global: { provide } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof dock>>
const buttons = (page: Page) => page.findAll('button').map((b) => b.text())
const press = (page: Page, text: string) => page.findAll('button').find((b) => b.text() === text)!.trigger('click')

describe('an unknown outcome', () => {
    it('says what is known of the step, and asks for it apart from the page', async () => {
        const page = await dock([step])
        expect(fetched.mock.calls[0][0]).toBe('/projects/p/runs/r/outcome')
        for (const text of ['Nobody knows how the last attempt of implement ended.', 'Process', 'Ended. Reel checked.', 'Files', 'Different from how the stage found them.', 'Repeat goes on from the files as they are.'])
            expect(page.text()).toContain(text)
        expect(buttons(page)).toEqual(['Repeat', 'Cancel the run'])
        await press(page, 'Repeat')
        expect(page.emitted('act')).toEqual([['repeat', { node: 'n2', stop: 7 }]])
    })

    it('says "no data" where the record holds no cause, and the cause where it does', async () => {
        const bare = await dock([step])
        expect(bare.find('.nod[title="The record does not say why."]').exists()).toBe(true)
        const cause = 'Reel itself stopped while implement was under way.'
        const said = await dock([step], { reason: cause })
        expect(said.text()).toContain(cause)
        expect(said.find('.nod').exists()).toBe(false)
        const running = await dock([step], { reason: 'the process of a lost attempt may still run', stillRuns: true })
        expect(running.find('.nod[title="The record does not say why."]').exists()).toBe(false)
    })

    it('says what it does not know', async () => {
        const page = await dock([{ ...step, process: 'may_run', files: 'busy' }], { stillRuns: true })
        expect(page.text()).toContain('May still be running. Nothing new was started in the same files.')
        expect(page.text()).toContain('Not known while the process may be running.')
        expect(page.text()).toContain('Reel tries to stop it again when you press Repeat. If this comes back, restart your Mac.')
        expect(page.text()).not.toContain('Its process may still be running')
    })

    it('can be repeated or cancelled while it is looked at, and after a look that failed', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new Error('down'))))
        const page = mount(Dock, { props: { waiting, runClass: 'T1', busy: false, address: '/projects/p/runs/r' } })
        await page.vm.$nextTick()
        expect(page.text()).toContain('Looking at what is known')
        expect(buttons(page)).toEqual(['Repeat', 'Cancel the run'])
        await flushPromises()
        expect(page.text()).toContain('could not be read')
        expect(buttons(page)).toEqual(['Repeat', 'Cancel the run', 'Ask again'])
    })

    it('tells the branch and the pull request of a sending', async () => {
        const page = await dock([sent()], { stage: 'ship' })
        expect(page.text()).toContain(branch + ' is on GitHub.')
        expect(page.text()).toContain('#84 is open.')
        expect(page.find('a').attributes('href')).toBe('https://github.com/o/n/pull/84')
        expect(page.text()).toContain('Repeat is safe: it uses this branch and this pull request and opens no second one.')
        expect(page.text()).not.toContain('Process')
    })

    it('never takes silence for none, and asks again', async () => {
        const page = await dock([sent({ remote: 'unknown', pull: 'unknown', number: 0, url: '' }), sent({ pull: 'merged' })], { stage: 'ship' })
        expect(page.text()).toContain('Not known: GitHub did not answer.')
        expect(page.text()).not.toMatch(/None|not on GitHub/)
        await press(page, 'Ask again')
        await flushPromises()
        expect(page.text()).toContain('#84 is merged.')
        expect(page.text()).not.toContain('Repeat is safe')
        expect(buttons(page)).toEqual(['Repeat', 'Cancel the run'])
    })

    it('does not blame a forge that was not asked', async () => {
        const page = await dock([sent({ remote: 'unasked', pull: 'unasked', number: 0, url: '' })], { stage: 'ship' })
        expect(page.text()).toContain('Not known: Reel could not ask GitHub. Check the account of this project in its settings.')
        expect(page.text()).not.toContain('did not answer')
        expect(buttons(page)).toContain('Ask again')
    })

    it('looks again when the person comes back, and keeps nothing old after a look that failed', async () => {
        const page = await dock([sent(), sent({ pull: 'closed' }), { ...sent(), error: 'the run has moved on' }], { stage: 'ship' })
        window.dispatchEvent(new Event('focus'))
        expect(page.text()).toContain('#84 is open.')
        await flushPromises()
        expect(page.text()).toContain('#84 is closed.')
        expect(page.text()).not.toContain('Repeat is safe')
        window.dispatchEvent(new Event('focus'))
        await flushPromises()
        expect(page.text()).toContain('the run has moved on')
        expect(page.text()).not.toContain('#84')
    })

    it('says of a cancelled sending too that a lost process may run', async () => {
        const page = await dock([sent()], { stage: 'ship', stillRuns: true, cancel: { by: 'you', at, why: '' } })
        expect(page.text()).toContain('Its process may still be running. Reel tries to stop it again when you cancel the run.')
    })

    it('keeps saying at a sending that a lost process may run', async () => {
        const page = await dock([sent()], { stage: 'ship', stillRuns: true })
        expect(page.text()).toContain('Its process may still be running, so nothing new was started in the same files.')
        expect(page.text()).toContain('#84 is open.')
    })

    it('tells other work under the name apart', async () => {
        const page = await dock([sent({ remote: 'other', pull: 'none', number: 0, url: '' })], { stage: 'ship' })
        expect(page.text()).toContain(branch + ' is on GitHub and holds other work than this run made.')
        expect(page.text()).toContain('None of this run.')
        expect(page.text()).toContain('Repeat never overwrites that branch.')
    })

    it('says where a branch is that is not on the forge, in its words', async () => {
        const page = await dock([sent({ local: 'ours', remote: 'none', pull: 'none', number: 0, url: '' })], { stage: 'ship' }, words('GitLab', 'merge request'))
        expect(page.text()).toContain(branch + ' is in your repository, not on GitLab.')
        expect(page.text()).toContain('Merge request')
        expect(page.text()).not.toContain('GitHub')
    })

    it('says what to check and what to press where nothing of a sending is out there', async () => {
        const page = await dock([sent({ local: 'none', remote: 'none', pull: 'none', number: 0, url: '' })], { stage: 'ship', reason: 'Reel itself stopped while ship was under way.' })
        expect(page.text()).toContain('a git push may still be going on for about two minutes. Then press Ask again, and if the branch is still missing, press Repeat.')
        expect(buttons(page)).toEqual(['Repeat', 'Cancel the run', 'Ask again'])
    })

    it('says that a repeat sends what is missing, and where to look when nobody answers', async () => {
        const half = await dock([sent({ pull: 'none', number: 0, url: '' })], { stage: 'ship' })
        expect(half.text()).toContain('Repeat is safe: it uses this branch and sends only what is missing.')
        const silent = await dock([sent({ remote: 'unknown', pull: 'unknown', number: 0, url: '' })], { stage: 'ship' })
        expect(silent.text()).toContain('Look on GitHub for the branch and its pull request first.')
    })

    it('that was to be cancelled can only be cancelled: Reel refuses a repeat', async () => {
        const page = await dock([step], { cancel: { by: 'you', at, why: 'no longer needed' } })
        expect(page.text()).toContain('You asked to cancel this run, and nobody knows how its last attempt ended.')
        expect(page.text()).toContain('You, ' + minutes(Date.parse(at)) + ': no longer needed')
        expect(page.text()).toContain('Different from how the stage found them.')
        expect(page.text()).not.toContain('Repeat')
        expect(buttons(page)).toEqual(['Cancel the run'])
        await press(page, 'Cancel the run')
        await press(page, 'Cancel the run')
        expect(page.emitted('act')).toEqual([['cancel', { node: 'n2', stop: 7 }]])
    })
})

describe('the decisions of a run', () => {
    const entry = (over: Partial<Intervention>): Intervention => ({ at, by: 'person', stage: 'implement', kind: 'pause', question: '', choice: 'pause', reason: '', for: '', ...over })
    const history = [
        entry({ by: 'autopilot', kind: 'answer', stage: 'analyze', question: 'Which format?', choice: 'CSV', reason: 'recommended' }),
        entry({ by: 'reel', kind: 'repair', stage: 'review', choice: 'repair', reason: 'F1 is open' }),
        entry({ kind: 'resume-is-a-choice', question: 'A new question?', choice: 'yes' }),
        entry({ choice: 'resume' }),
        entry({ kind: 'merge', stage: '', choice: 'leave', for: '3'.repeat(40) }),
        entry({ by: 'reel', kind: 'pull.hold', stage: '', choice: '' }),
        entry({ kind: 'script.stop', stage: '', choice: '.reel/hooks/deploy.sh' }),
        entry({ kind: 'stop', choice: 'stop', reason: 'it was rewriting the parser' }),
    ]
    const panel = () => mount(SidePanel, { props: { events: [], stages: [], older: false, live: true, history }, global: { provide: words('GitLab', 'merge request') } })

    it('stand beside the journal, which is what is open at first', async () => {
        const page = panel()
        expect(page.text()).toContain('No events yet.')
        expect(page.text()).not.toContain('it was rewriting the parser')
        await page.findAll('button').find((b) => b.text() === 'Decisions')!.trigger('click')
        expect(page.text()).not.toContain('No events yet.')
        const rows = page.findAll('li').map((li) => li.text().replace(/\s+/g, ' '))
        expect(rows).toHaveLength(history.length)
        // The newest is first.
        const want = [
            ['You stopped the stage · implement', 'it was rewriting the parser'],
            ['You stopped a script .reel/hooks/deploy.sh'],
            ['Reel kept the merge request from being merged', 'the run was paused'],
            ['You left the merge request open', 'for 3333333'],
            ['You resumed the run · implement', 'No reason named'],
            ['You answered “A new question?”: yes · implement', 'No reason named'],
            ['Reel sent the change back · review', 'F1 is open'],
            ['Autopilot answered “Which format?”: CSV · analyze', 'recommended'],
        ]
        want.forEach((texts, i) => texts.forEach((text) => expect(rows[i]).toContain(text)))
    })

    it('say that there are none', async () => {
        const page = mount(SidePanel, { props: { events: [], stages: [], older: false, live: false, history: [] } })
        await page.findAll('button').find((b) => b.text() === 'Decisions')!.trigger('click')
        expect(page.text()).toContain('Nobody has decided anything about this run.')
    })
})
