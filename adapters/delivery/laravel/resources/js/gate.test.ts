import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import { router } from '@inertiajs/vue3'
import Project from './pages/Project.vue'
import Dropdown from './components/Dropdown.vue'
import TaskRoute from './components/TaskRoute.vue'
import type { Gate, Run, Waiting } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: vi.fn(), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
afterEach(() => vi.mocked(router.post).mockReset())

const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const press = (key: string, target: EventTarget = document.body) =>
    target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }))

/** Names why it is sent back, which every way back waits for. */
async function because(page: any, cause = 'wrong_result') {
    page.findAllComponents(Dropdown).find((d: any) => d.props('label') === 'Why it is sent back').vm.$emit('update:modelValue', cause)
    await nextTick()
}

const at = '2026-01-01T12:00:00Z'
const run: Run = {
    id: 'r1', task: 'big-change', class: 'T3', mode: 'manual', status: 'waiting', need: 'gate', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at, strip: ['waiting'], baseCommit: 'abc', readAt: at,
    stages: [], sums: [], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 }, cancelling: false, left: '', judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
    reach: 'pull_request', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null,
}
const text = '# Design\n\n<img src=x onerror=alert(1)> **bold**\n' + 'one more line\n'.repeat(4000) + 'the very end\n'
const gate: Gate = {
    digest: 'd1', documents: [{ kind: 'design', node: 'n-design', text, changes: null }],
    questions: [
        { text: 'Which store?', context: 'Both <b>work</b>.', options: ['sqlite', 'files'], recommended: 'sqlite, it is there' },
        { text: 'A page?', context: '', options: [], recommended: 'yes, a small one' },
    ],
}
const waiting: Waiting = {
    need: 'gate', reason: '', stage: 'design', error: '', node: 'n4', stop: 30, raised: '', higher: false, questions: [], gate,
}
const show = (part: Partial<Waiting> = {}, ran: Partial<Run> = {}) =>
    mount(Project, {
        attachTo: document.body,
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], now: at, run: { ...run, ...ran }, node: null, waiting: { ...waiting, ...part },
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
    })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const off = (page: Page, name: string) => button(page, name).attributes('disabled') !== undefined
const primary = (page: Page) => page.findAll('.dock .btn.primary').map((b) => b.text())
const own = (page: Page, question: string) => page.find('input[aria-label="Your own answer to: ' + question + '"]')
const remark = (page: Page) => page.find('.dock textarea')
const specText = '# Specification\n\n<script>alert(1)</script> as written\n' + 'a long line\n'.repeat(500) + 'its end\n'
const altsText = '# Alternatives\n\n**Delete** the row.\n'
const three: Gate = {
    ...gate,
    documents: [
        { kind: 'specification', node: 'n-specification', text: specText, changes: null },
        { kind: 'alternatives', node: 'n-alternatives', text: altsText, changes: null },
        { kind: 'design', node: 'n-design', text, changes: null },
    ],
}
const critical = (part: Partial<Waiting> = {}) => show({ gate: three, ...part }, { class: 'T4' })
const turn = (page: Page, name: string) => page.findAll('.run-tab').find((b) => b.text() === name)!.trigger('click')
/** Has every text of the gate on the screen once, without which there is no yes. */
async function readAll(page: Page) {
    await turn(page, 'Artifacts')
    for (const item of items(page)) await item.trigger('click')
    await turn(page, 'Your decision')
}
const items = (page: Page) => page.findAll('.arts-branch')[0].findAll('.arts-item')

describe('a design that waits', () => {
    it('is shown whole among the artifacts, as text and never as markup', async () => {
        const page = show()
        await turn(page, 'Artifacts')
        const shown = page.find('.design')
        expect(items(page).map((b) => [b.text(), b.attributes('aria-pressed')])).toEqual([['Design', 'true']])
        expect(shown.find('h2').text()).toBe('Design')
        expect(shown.find('pre.artifact-text.whole').element.textContent).toBe(text)
        expect(page.find('img').exists()).toBe(false)
        expect(page.find('.dock .design').exists()).toBe(false)
        expect(page.find('.dock').text()).toContain('Read the design, then approve it or send it back.')
        // One document needs no word on which of them the remark is.
        expect(page.find('.dock .seg').exists()).toBe(false)
    })

    it('is decided on a tab of its own, which waits in sight and is not opened for the person', async () => {
        const page = show()
        const tabs = () => page.findAll('.run-tab').map((b) => [b.text(), b.attributes('aria-pressed'), b.classes('asks')])
        expect(tabs()).toEqual([['Stages and journal', 'true', false], ['Artifacts', 'false', false], ['Your decision', 'false', true]])
        expect(page.findAll('.dock')).toHaveLength(1)
        expect(page.find('.dock').isVisible()).toBe(false)
        await turn(page, 'Your decision')
        expect(page.find('.dock').isVisible()).toBe(true)
        expect(page.find('.route').isVisible()).toBe(false)
        // What was written stays while the text is read again.
        await remark(page).setValue('half written')
        await turn(page, 'Artifacts')
        await turn(page, 'Your decision')
        expect((remark(page).element as HTMLTextAreaElement).value).toBe('half written')
        expect(sent()).toEqual([])
    })

    it('takes no option for the recommendation that only begins like it', async () => {
        const ask = (options: string[], recommended: string) =>
            show({ gate: { ...gate, questions: [{ text: 'Now?', context: '', options, recommended }] } }).findAll('.dock .option[aria-pressed="true"]').map((b) => b.find('b').text())
        expect(ask(['No', 'Yes'], 'Not now: it can wait')).toEqual(['Not now: it can wait'])
        expect(ask(['Да', 'Нет'], 'Данные сначала')).toEqual(['Данные сначала'])
        expect(ask(['No', 'Yes'], 'No change before spring')).toEqual(['No change before spring'])
        expect(ask(['No', 'Yes'], 'No, it can wait')).toEqual(['No'])
        expect(ask(['No', 'Yes'], 'Yes')).toEqual(['Yes'])
        expect(ask(['sqlite', 'sqlite - in memory'], 'sqlite - in memory — it is there')).toEqual(['sqlite - in memory'])
    })

    it('asks each question with the recommendation chosen, and approves as it is', async () => {
        const page = show()
        await readAll(page)
        const dock = page.find('.dock')
        expect(dock.text()).toContain('Both <b>work</b>.')
        expect(dock.text()).toContain('Recommended: sqlite, it is there')
        expect(dock.findAll('.option').map((b) => b.attributes('aria-pressed'))).toEqual(['true', 'false', 'true'])
        expect(dock.findAll('.option')[2].text()).toContain('yes, a small one')
        expect(primary(page)).toEqual(['Approve the design'])
        expect(off(page, 'Approve the design')).toBe(false)
        expect(off(page, 'Send back to design')).toBe(true)
        await button(page, 'Approve the design').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/approve', { node: 'n4', stop: 30, digest: 'd1' }]])
    })

    it('cannot be approved after any change, and sends what differs with the remark', async () => {
        for (const change of [
            (page: Page) => page.findAll('.dock .option')[1].trigger('click'),
            (page: Page) => own(page, 'A page?').setValue('no page'),
            (page: Page) => remark(page).setValue('say what it costs'),
        ]) {
            const page = show()
            await readAll(page)
            await change(page)
            expect(off(page, 'Approve the design')).toBe(true)
            // Nothing is chosen for the person, and a gate has no check to name.
            expect(off(page, 'Send back to design')).toBe(true)
            const why = (page.findAllComponents(Dropdown) as any[]).find((d) => d.props('label') === 'Why it is sent back')
            expect(why.props('options').map((o: { value: string }) => o.value)).toEqual(['wrong_result', 'missing_part', 'other_approach', 'unclear_task', 'other'])
            await because(page)
            expect(off(page, 'Send back to design')).toBe(false)
            expect(primary(page)).toEqual(['Send back to design'])
            page.unmount()
        }
        const page = show()
        await readAll(page)
        // Back to the recommendation and a blank remark: nothing differs.
        await page.findAll('.dock .option')[1].trigger('click')
        await page.findAll('.dock .option')[0].trigger('click')
        await remark(page).setValue('  ')
        expect(off(page, 'Approve the design')).toBe(false)
        await page.findAll('.dock .option')[1].trigger('click')
        await remark(page).setValue('say what it costs')
        await because(page)
        await button(page, 'Send back to design').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/design-answer', {
            node: 'n4', stop: 30, digest: 'd1', choices: [{ id: 'Which store?', choice: 'files' }], remark: 'say what it costs', about: '', draft: '', cause: 'wrong_result',
        }]])
    })

    it('is never approved by the keyboard, and digits only choose', async () => {
        const page = show()
        await readAll(page)
        press('Enter')
        press('Enter', own(page, 'Which store?').element)
        press('Enter', remark(page).element)
        press('1', remark(page).element)
        expect(sent()).toEqual([])
        expect(off(page, 'Approve the design')).toBe(false)
        // The decision may be out of sight: a digit pressed outside it changes nothing.
        press('2')
        press('2', page.find('.design').element)
        press('2', page.find('.run-tab').element)
        await page.vm.$nextTick()
        expect(off(page, 'Approve the design')).toBe(false)
        press('2', page.find('.dock .option').element)
        await page.vm.$nextTick()
        expect(off(page, 'Approve the design')).toBe(true)
        press('Enter')
        expect(sent()).toEqual([])
    })

    it('keeps what was typed through a refresh, and starts again at another stop or text', async () => {
        const page = show()
        await remark(page).setValue('half written')
        await page.setProps({ waiting: { ...waiting, gate: { ...gate } } })
        expect((remark(page).element as HTMLTextAreaElement).value).toBe('half written')
        for (const next of [{ stop: 31 }, { gate: { ...gate, digest: 'd2' } }]) {
            await remark(page).setValue('half written')
            await page.setProps({ waiting: { ...waiting, ...next } })
            expect((remark(page).element as HTMLTextAreaElement).value).toBe('')
        }
    })

    it('says when it asks nothing, and can still be sent back with a remark', async () => {
        const page = show({ gate: { ...gate, questions: [] } })
        expect(page.find('.dock').text()).toContain('The design asks nothing: it only needs your yes.')
        await remark(page).setValue('one thing')
        await because(page)
        await button(page, 'Send back to design').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/design-answer', { node: 'n4', stop: 30, digest: 'd1', choices: [], remark: 'one thing', about: '', draft: '', cause: 'wrong_result' }]])
    })

    it('shows what changed since the answer, and the whole on a press', async () => {
        const page = show({
            gate: { ...gate, documents: [{ kind: 'design', node: 'n-design', text, changes: { changed: [{ title: 'Storage', text: '## Storage\n\n<i>Files.</i>' }], same: ['the opening', 'Cost'], gone: ['Cache'] } }] },
        })
        const shown = page.find('.design')
        expect(shown.find('h2').text()).toBe('Design, changed since your answer')
        expect(shown.findAll('pre').map((p) => p.element.textContent)).toEqual(['## Storage\n\n<i>Files.</i>'])
        expect(shown.text()).toContain('Not changed: the opening, Cost')
        expect(shown.text()).toContain('Removed: Cache')
        expect(shown.find('i').exists()).toBe(false)
        await button(page, 'Show the whole design').trigger('click')
        expect(shown.findAll('pre').map((p) => p.element.textContent)).toEqual([text])
        await button(page, 'Show what changed').trigger('click')
        expect(shown.findAll('pre')).toHaveLength(1)
        expect(shown.text()).toContain('Removed: Cache')
    })

    it('that cannot be read says so and offers only to cancel', async () => {
        const page = show({ gate: null, error: 'The design cannot be read: its file was removed outside Reel.' })
        expect(page.find('.design').exists()).toBe(false)
        expect(page.find('.dock').text()).toContain('its file was removed outside Reel')
        expect(page.find('.dock').text()).not.toContain('Read the design')
        expect(page.findAll('.dock button').map((b) => b.text())).toEqual(['Cancel the run'])
        await page.find('.dock button').trigger('click')
        await page.find('.dock .btn.danger').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/cancel', { node: 'n4', stop: 30 }]])
    })

    it('cancels from the gate too, once confirmed', async () => {
        const page = show()
        await page.findAll('.dock button').find((b) => b.text() === 'Cancel the run')!.trigger('click')
        expect(sent()).toEqual([])
        await page.find('.dock .btn.danger').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/cancel', { node: 'n4', stop: 30 }]])
    })
})

describe('three texts that wait', () => {
    it('are listed in order, each shown whole, as text and never as markup', async () => {
        const page = critical()
        await turn(page, 'Artifacts')
        expect(items(page).map((b) => b.text())).toEqual(['Specification', 'Alternatives', 'Design'])
        for (const [at, whole] of [specText, altsText, text].entries()) {
            await items(page)[at].trigger('click')
            expect(items(page).map((b) => b.attributes('aria-pressed') === 'true')).toEqual([0, 1, 2].map((n) => n === at))
            const seen = page.findAll('.design').filter((s) => s.isVisible())
            expect(seen.map((s) => s.find('pre.artifact-text.whole').element.textContent)).toEqual([whole])
        }
        expect(page.find('script').exists()).toBe(false)
        expect(new Set(page.findAll('.design').map((s) => s.attributes('aria-labelledby'))).size).toBe(3)
        expect(page.find('.dock').text()).toContain('the specification, the alternatives and the design')
    })

    it('are approved together, under one digest', async () => {
        const page = critical()
        await readAll(page)
        expect(primary(page)).toEqual(['Approve all three'])
        await button(page, 'Approve all three').trigger('click')
        expect(sent()).toEqual([['/projects/p/runs/r1/approve', { node: 'n4', stop: 30, digest: 'd1' }]])
    })

    it('get no yes before each was on the screen, and the decision leads to those left', async () => {
        const page = critical()
        await turn(page, 'Your decision')
        const left = () => page.findAll('.gate-unread button').map((b) => b.text())
        expect(off(page, 'Approve all three')).toBe(true)
        expect(left()).toEqual(['Open the design', 'Open the specification', 'Open the alternatives'])
        await button(page, 'Approve all three').trigger('click')
        expect(sent()).toEqual([])
        await button(page, 'Open the alternatives').trigger('click')
        expect(page.findAll('.design').filter((d) => d.isVisible()).map((d) => d.find('pre').element.textContent)).toEqual([altsText])
        await turn(page, 'Your decision')
        expect(left()).toEqual(['Open the design', 'Open the specification'])
        await readAll(page)
        expect(page.find('.gate-unread').exists()).toBe(false)
        expect(off(page, 'Approve all three')).toBe(false)
        // Other texts are read anew.
        await page.setProps({ waiting: { ...waiting, gate: { ...three, digest: 'd2' } } })
        expect(off(page, 'Approve all three')).toBe(true)
        expect(left()).toHaveLength(3)
    })

    it('are sent back to the one the remark is on', async () => {
        const sentBack = async (on: number, said: string, button_: string) => {
            const page = critical()
            await readAll(page)
            const about = page.find('.dock .seg')
            expect(about.findAll('button').map((b) => [b.text(), b.attributes('aria-pressed')])).toEqual([['Design', 'true'], ['Specification', 'false'], ['Alternatives', 'false']])
            await about.findAll('button')[on].trigger('click')
            // A text chosen with no remark is no change.
            expect(off(page, 'Approve all three')).toBe(false)
            await page.findAll('.dock .option')[1].trigger('click')
            await remark(page).setValue(said)
            await because(page)
            await button(page, button_).trigger('click')
            page.unmount()
        }
        // Without a remark nothing is on a text, and the answers are the design's.
        await sentBack(1, '', 'Send back to design')
        await sentBack(1, 'who may ask', 'Send back to specify')
        await sentBack(2, 'one more way', 'Send back to alternatives')
        await sentBack(0, 'cheaper', 'Send back to design')
        const answer = (text: string, on: string) => ['/projects/p/runs/r1/design-answer', {
            node: 'n4', stop: 30, digest: 'd1', choices: [{ id: 'Which store?', choice: 'files' }], remark: text, about: on, draft: '', cause: 'wrong_result',
        }]
        expect(sent()).toEqual([answer('', ''), answer('who may ask', 'specification'), answer('one more way', 'alternatives'), answer('cheaper', 'design')])
    })

    it('says which changed since the answer, and opens an unchanged one whole on a press', async () => {
        const same = { changed: [], same: ['the opening'], gone: [] }
        const page = critical({
            gate: {
                ...three,
                documents: [
                    { kind: 'specification', node: 'n-specification', text: specText, changes: { changed: [{ title: 'Behaviour', text: '## Behaviour\n\nNew.' }], same: [], gone: [] } },
                    { kind: 'alternatives', node: 'n-alternatives', text: altsText, changes: same },
                    { kind: 'design', node: 'n-design', text, changes: { changed: [], same: [], gone: ['Cache'] } },
                ],
            },
        })
        const shown = page.findAll('.design')
        expect(shown.map((s) => s.find('h2').text())).toEqual([
            'Specification, changed since your answer', 'Alternatives, not changed since your answer', 'Design, changed since your answer',
        ])
        expect(shown[1].find('pre').exists()).toBe(false)
        expect(shown[1].text()).not.toContain('the opening')
        await button(page, 'Show the whole alternatives').trigger('click')
        expect(shown[1].findAll('pre').map((p) => p.element.textContent)).toEqual([altsText])
        expect(shown[0].findAll('pre').map((p) => p.element.textContent)).toEqual(['## Behaviour\n\nNew.'])
    })
})

describe('what names the three texts', () => {
    const stages = ['specification', 'alternatives', 'design'].map((writes) => ({ name: writes, writes, executor: { runtime: 'claude-code', provider: 'subscription', model: 'sonnet' }, nodes: [] })) as unknown as Run['stages']

    it('is the line after the yes', () => {
        const said = (by: 'person' | 'reel') => show({ need: 'attempts', gate: null }, { class: 'T4', stages, approved: { by, at } }).text()
        expect(said('person')).toContain('You approved the specification, the alternatives and the design.')
        expect(said('reel')).toContain('Reel approved the specification, the alternatives and the design itself: this run goes without stops.')
    })

    it('is the sentence for criteria that are not written yet', () => {
        expect(show({ need: 'attempts', gate: null }, { class: 'T4', stages }).find('.judged').text()).toContain('The specification writes the criteria.')
    })

    it('is the person’s step of the route', () => {
        const person = { runtime: 'person', provider: '', model: '' }
        const agent = { runtime: 'claude-code', provider: 'subscription', model: 'sonnet' }
        const route = [
            { name: 'specify', writes: 'specification', executor: agent },
            { name: 'alternatives', writes: 'alternatives', executor: agent },
            { name: 'design', writes: 'design', executor: agent },
            { name: 'gate', writes: '', executor: person },
        ]
        const page = mount(TaskRoute, { props: { routes: { error: '', classes: [{ class: 'T4', why: '', stages: route }] } } })
        expect(page.find('li').text()).toContain('your yes to the specification, the alternatives and the design')
    })
})

describe('after the yes', () => {
    it('the run says who said it, and says nothing without one', () => {
        const said = (approved: Run['approved']) => show({ need: 'attempts', gate: null }, { approved }).text()
        expect(said({ by: 'person', at })).toContain('You approved the design.')
        expect(said({ by: 'reel', at })).toContain('Reel approved the design itself: this run goes without stops.')
        expect(said(null)).not.toContain('approved the design')
    })
})

describe('the route of a new task', () => {
    const executor = { runtime: 'claude-code', provider: 'subscription', model: 'sonnet' }
    const routes = (why: string) => ({
        error: '',
        classes: [{
            class: 'T3', why,
            stages: why ? [] : [
                { name: 'design', writes: 'design', executor },
                { name: 'gate', writes: '', executor: { runtime: 'person', provider: '', model: '' } },
            ],
        }],
    })

    it('shows the gate as the person’s step', () => {
        const page = mount(TaskRoute, { props: { routes: routes('') } })
        expect(page.find('li').text()).toMatch(/^T3\s+design, your yes to the design$/)
    })

    it('says why a route cannot start', () => {
        const page = mount(TaskRoute, { props: { routes: routes('The route of T3 writes a change and has no design before it.') } })
        expect(page.text()).toContain('has no design before it')
        expect(page.text()).not.toContain('No class has a route')
    })
})
