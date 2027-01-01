import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref } from 'vue'
import History from './components/History.vue'
import JournalRaw from './components/JournalRaw.vue'
import Project from './pages/Project.vue'
import Dropdown from './components/Dropdown.vue'
import { daemon, socket, Socket, type Asked } from './testterminal'
import type { Discuss, Gate, Node, Run, Stage, Talk, Waiting } from './types'

vi.mock('./socket', () => ({ frameProps: [], choose: (visit: (done: () => void) => void) => visit(() => {}), useLive: () => ref('live') }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn(), reload: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
// The screen itself is the terminal's to test.
vi.mock('./components/Terminal.vue', () => ({ default: { template: '<div class="screen"></div>' } }))
enableAutoUnmount(afterEach)

let asked: Asked[]
beforeEach(() => {
    sessionStorage.clear()
    vi.mocked(router.post).mockReset()
    vi.mocked(router.get).mockReset()
    document.head.innerHTML = '<meta name="csrf-token" content="t0ken">'
    asked = daemon(async () => ({ id: 't1', talk: 'talk-1', error: '' }))
})
afterEach(() => vi.unstubAllGlobals())

const at = '2026-01-01T12:00:00Z'
const executor = { runtime: 'claude-code', provider: 'anthropic', model: 'sonnet' }
const brief = (name: string, id: string): Stage => ({
    name, reads: [], writes: name === 'design' ? 'design' : 'change', executor,
    nodes: [{ id, status: 'completed', from: '', wrote: '', attempts: [], waits: [], sums: [], maxAttempts: 2 }],
})
const run: Run = {
    id: 'r1', task: 'rename-cart', class: 'T1', mode: 'manual', status: 'running', need: '', reason: '',
    evaluation: 'not_verified', acceptance: '', createdAt: at, strip: ['running'], baseCommit: 'abc', readAt: at,
    stages: [brief('analyze', 'n1'), brief('implement', 'n2')], sums: [], times: { workMs: 0, waitingMs: 0, running: true, unknown: 0 },
    cancelling: false, left: '', judged: null, criteria: { items: [], source: '', error: '' }, next: '', previous: '',
    reach: 'merge', mergeSince: null, allowed: false, asked: null, asksMerge: false, merge: null, pause: null,
    stoppable: null, stopped: null, held: false,
}
const discuss = (part: Partial<Discuss> = {}): Discuss => ({
    no: '', ask: '', stops: false, then: [], continues: false, cost: null, talks: 0, ...part,
})
const node = (part: Partial<Node> = {}): Node => ({
    id: 'n2', stage: 'implement', status: 'completed', from: '', inputs: [], output: null, executor, instructionVersion: '1',
    maxAttempts: 2, attempts: [], sums: [], discuss: discuss(), ...part,
})
const talk = (part: Partial<Talk> = {}): Talk => ({
    name: 'talk-1', node: 'n2', stage: 'implement', live: false, started: at, ended: '', how: '', holds: false,
    before: '', note: '', draft: null, ...part,
})
const draft = { digest: 'd-agreed', text: 'Leave the database <b>as it is</b>.', node: 'n2', stage: 'implement', accepted: [] }
const agreed = (part: Partial<Talk> = {}) => talk({ how: 'agreement', holds: true, ended: at, draft, ...part })
const waiting = (part: Partial<Waiting> = {}): Waiting => ({
    need: 'discussed', reason: '', stage: 'verify', error: '', node: 'n2', stop: 3, raised: '', higher: false, questions: [], ...part,
})

interface Given {
    run?: Partial<Run>
    node?: Node | null
    waiting?: Waiting | null
    talk?: Talk | null
}
const show = (given: Given = {}) =>
    mount(Project, {
        attachTo: document.body,
        props: {
            projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
            runs: [], now: at, run: { ...run, ...given.run }, node: given.node === undefined ? node() : given.node,
            waiting: given.waiting ?? null, talk: given.talk ?? null,
            journal: { run: 'r1', events: [], cursor: 0, before: 0, older: false, replaced: false },
        },
    })
type Page = ReturnType<typeof show>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)
const press = async (page: Page, name: string) => {
    await button(page, name)!.trigger('click')
    await flushPromises()
}
// The header has a cancel of its own, by another name.
const cancels = (page: Page) => page.findAll('.main button').some((b) => b.text() === 'Cancel the run')
const sent = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
const answered = async (errors?: Record<string, string>) => {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}
const bodies = () => asked.map((a) => [a.path, JSON.parse(a.init.body as string)])
const chat = (page: Page) => page.find('.conversation')

/** Names why it is sent back, which every way back waits for. */
async function because(page: any, cause = 'wrong_result') {
    page.findAllComponents(Dropdown).find((d: any) => d.props('label') === 'Why it is sent back').vm.$emit('update:modelValue', cause)
    await nextTick()
}

async function open(page: Page, name = 'Discuss') {
    await press(page, name)
    socket().accept()
    socket().tell({ type: 'started' })
    await flushPromises()
}
async function ended(why = '') {
    socket().tell({ type: 'ended', why })
    await flushPromises()
}

describe('discussing a step', () => {
    it('opens a terminal for the node, and says what happens to the run', async () => {
        const page = show({ run: { stoppable: { attempt: 'a1', node: 'n2', asked: false } } })
        await open(page)
        expect(bodies()).toEqual([['/projects/p/runs/r1/talk', { node: 'n2' }]])
        expect(chat(page).find('.screen').exists()).toBe(true)
        expect(chat(page).text()).toContain('Discussing implement')
        expect(chat(page).text()).toContain('implement goes on working. When it has finished, the run waits for this conversation.')
    })

    it('stands beside Stop this stage, and says why it cannot be redone or opened', async () => {
        const page = show({ node: node({ discuss: discuss({ ask: 'The run is completed.' }) }), run: { status: 'completed' } })
        await open(page)
        expect(chat(page).text()).toContain('The agent answers and changes nothing.')
        expect(chat(page).text()).toContain('The run is completed. Nothing can be run again from here, so you can only ask.')

        const off = show({ node: node({ discuss: discuss({ no: 'This data directory shows a demo.' }) }) })
        expect(button(off, 'Discuss')!.attributes('disabled')).toBeDefined()
        expect(off.text()).toContain('This data directory shows a demo.')
    })

    it('counts what was said apart, and never as zero', () => {
        const paid = show({ node: node({ discuss: discuss({ talks: 2, cost: 0.03 }) }) })
        expect(paid.find('.talk-cost').text()).toContain('Conversations')
        expect(paid.find('.talk-cost').text()).toContain('$0.03 estimated')
        const unknown = show({ node: node({ discuss: discuss({ talks: 1 }) }) })
        expect(unknown.find('.talk-cost').text()).toContain('no data')
        expect(show().find('.talk-cost').exists()).toBe(false)
    })

    it('ends through Reel, which keeps the socket until the agent has stopped', async () => {
        const page = show()
        await open(page)
        await press(page, 'End the conversation')
        expect(sent()).toEqual([['/projects/p/runs/r1/talk/end', { talk: 'talk-1' }]])
        expect(Socket.all.at(-1)!.closed).toBe(false)
        await answered()
        await ended()
        expect(chat(page).exists()).toBe(false)
    })

    it('ends quietly when the agent stops before Reel has answered', async () => {
        const page = show()
        await open(page)
        await press(page, 'End the conversation')
        socket().drop()
        await flushPromises()
        expect(chat(page).exists()).toBe(false)
        expect(page.find('[role="alert"]').exists()).toBe(false)
    })

    it('calls no conversation of its own broken off while the run catches up', async () => {
        const page = show()
        await open(page)
        await page.setProps({ run: { ...run, status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: talk({ live: true, holds: true }) })
        await press(page, 'End the conversation')
        await answered()
        await ended()
        expect(page.text()).not.toContain('broke off')
        expect(button(page, 'Go on')).toBeUndefined()
        expect(cancels(page)).toBe(false)
        expect(page.text()).toContain('The conversation is ending.')
        await page.setProps({ talk: talk({ how: 'ended', ended: at }), run: { ...run }, waiting: null })
        expect(page.text()).not.toContain('The conversation is ending.')
    })

    it('says why it could not open, in place, and tries again', async () => {
        asked = daemon(async () => ({ id: '', talk: '', error: 'Four terminals are open already.' }))
        const page = show()
        await press(page, 'Discuss')
        expect(chat(page).find('[role="alert"]').text()).toBe('Four terminals are open already.')
        expect(chat(page).find('.screen').exists()).toBe(false)
        await press(page, 'Try again')
        expect(asked).toHaveLength(2)
        await chat(page).findAll('button').find((b) => b.text() === 'Close')!.trigger('click')
        expect(chat(page).exists()).toBe(false)
    })

    it('stays open while another node is looked at', async () => {
        const page = show()
        await open(page)
        await page.setProps({ node: node({ id: 'n1', stage: 'analyze' }) })
        expect(chat(page).text()).toContain('Discussing implement')
        expect(Socket.all.at(-1)!.closed).toBe(false)
    })

    it('asks the browser before a reload while the agent is there', async () => {
        const page = show()
        const quiet = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(quiet)
        expect(quiet.defaultPrevented).toBe(false)
        await open(page)
        const asks = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(asks)
        expect(asks.defaultPrevented).toBe(true)
    })
})

describe('a conversation that broke off', () => {
    const broke = () => talk({ how: 'broken off', holds: true, ended: at, before: 'verify' })
    const paused = { status: 'waiting', need: 'discussed' }

    it('waits for the person, who goes on or discusses again', async () => {
        const page = show({ run: paused, waiting: waiting(), talk: broke() })
        expect(page.text()).toContain('Waiting for you before verify')
        expect(page.text()).toContain('The conversation about implement broke off.')
        expect(page.text()).toContain('Nothing was agreed, and nothing of this run is working.')
        // The dock of any other stop would offer to cancel the run.
        expect(cancels(page)).toBe(false)
        await press(page, 'Go on')
        expect(sent()).toEqual([['/projects/p/runs/r1/talk/leave', {}]])
        await answered()
        await press(page, 'Discuss implement again')
        expect(bodies()).toEqual([['/projects/p/runs/r1/talk', { node: 'n2' }]])
    })

    it('says why, when the socket of this window said so', async () => {
        const page = show()
        await open(page)
        await ended('The agent stopped with an error.')
        await page.setProps({ talk: broke(), run: { ...run, ...paused }, waiting: waiting() })
        expect(page.find('.dock').text()).toContain('The agent stopped with an error.')
        expect(page.findAll('[role="alert"]')).toHaveLength(0)
        // Another conversation's end is not this one's.
        await page.setProps({ talk: talk({ ...broke(), name: 'talk-2' }) })
        expect(page.find('.dock').text()).not.toContain('The agent stopped with an error.')
        expect(page.find('.dock').text()).toContain('It broke off at')
    })

    it('says that the run is still held where ending it did not let it go', () => {
        const page = show({ talk: talk({ how: 'ended', holds: true, ended: at, note: 'The checkout moved, so the run stays held.' }) })
        expect(page.text()).toContain('The run is still held after the conversation about implement.')
        expect(page.text()).toContain('The checkout moved, so the run stays held.')
        expect(button(page, 'Go on')).toBeDefined()
    })

    it('does not say nothing works while the stage still does', () => {
        const page = show({ run: { stoppable: { attempt: 'a1', node: 'n2', asked: false } }, talk: broke() })
        expect(page.text()).toContain('implement is still working. When it has finished, the run waits.')
        expect(page.text()).not.toContain('nothing of this run is working')
    })

    it('gives its place to the card when the socket drops', async () => {
        const page = show()
        await open(page)
        await page.setProps({ talk: talk({ live: true }) })
        socket().drop()
        await flushPromises()
        expect(chat(page).exists()).toBe(false)
        expect(page.find('[role="alert"]').text()).toContain('The connection broke, so Reel stopped the agent.')
        await page.setProps({ talk: broke(), run: { ...run, ...paused }, waiting: waiting() })
        expect(page.text()).toContain('The conversation about implement broke off.')
    })
})

describe('a second window', () => {
    it('sees that the conversation is open elsewhere, and offers no way to cancel the run', () => {
        const page = show({ run: { status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: talk({ live: true, holds: true }) })
        expect(page.text()).toContain('The conversation about implement is open in another window.')
        expect(cancels(page)).toBe(false)
        expect(button(page, 'Go on')).toBeUndefined()
    })
})

describe('what was agreed', () => {
    const text = (page: Page) => page.find<HTMLTextAreaElement>('.agreement textarea')
    const held = (more: Partial<Discuss> = {}) =>
        show({ run: { status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: agreed(), node: node({ discuss: discuss(more) }) })

    it('is a text to edit, shown as text, and says what runs again', () => {
        const page = held({ then: ['verify', 'consolidate'] })
        expect(page.text()).toContain('What you agreed about implement')
        expect(text(page).element.value).toBe(draft.text)
        expect(text(page).attributes('maxlength')).toBe('4000')
        expect(page.find('.agreement b').exists()).toBe(false)
        expect(page.text()).toContain('A new run of implement gets this text')
        expect(page.text()).toContain('After it these run again: verify, consolidate.')
        expect(button(page, 'Run implement again')).toBeDefined()
    })

    it('confirms the draft shown, with the text as edited', async () => {
        const page = held()
        await text(page).setValue('Only in code.')
        await press(page, 'Run implement again')
        expect(sent()).toEqual([['/projects/p/runs/r1/talk/confirm', { draft: 'd-agreed', text: 'Only in code.' }]])
        await answered()
        // Another draft is another text, and another name.
        await page.setProps({ talk: agreed({ draft: { ...draft, digest: 'd-second', text: 'Second.' } }) })
        expect(text(page).element.value).toBe('Second.')
        await press(page, 'Run implement again')
        expect(sent().at(-1)).toEqual(['/projects/p/runs/r1/talk/confirm', { draft: 'd-second', text: 'Second.' }])
    })

    it('stops a stage that still works first, and says so', async () => {
        const page = held({ stops: true })
        expect(page.text()).toContain('implement is still working.')
        await press(page, 'Stop implement and run it again')
        expect(sent()[0][0]).toBe('/projects/p/runs/r1/talk/confirm')
    })

    it('keeps the text when refused, and through a reload', async () => {
        const page = held()
        await text(page).setValue('My own words.')
        await press(page, 'Run implement again')
        await answered({ action: 'No agreement of that text waits.' })
        expect(page.find('.agreement [role="alert"]').text()).toBe('No agreement of that text waits.')
        expect(text(page).element.value).toBe('My own words.')
        await page.setProps({ talk: agreed() })
        expect(text(page).element.value).toBe('My own words.')
        page.unmount()
        expect(text(held()).element.value).toBe('My own words.')
    })

    describe('with criteria accepted before', () => {
        const words = 'Proven well enough for me, I accept it.'
        const accepted = [{ what: 'AC-01', words, named: false }, { what: 'AC-02', words: words + ' Seen.', named: true }]
        const about = () => agreed({ stage: 'verify', draft: { ...draft, stage: 'verify', accepted } })
        const listed = (more: Partial<Discuss> = {}) =>
            show({ run: { status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: about(), node: node({ discuss: discuss(more) }) })
        const boxes = (page: Page) => page.findAll<HTMLInputElement>('.agreement input[type="checkbox"]')
        const ticks = (page: Page) => boxes(page).map((b) => b.element.checked)

        it('lists them, ticked where the text names them', () => {
            const page = listed()
            const list = page.find('.agreement fieldset')
            expect(list.find('legend').text()).toBe('You accepted these as proven. A ticked one is taken back, and verify has to prove it again.')
            expect(list.findAll('label').map((l) => l.text())).toEqual(['Take back “AC-01”' + words, 'Take back “AC-02”' + words + ' Seen.'])
            expect(ticks(page)).toEqual([false, true])
        })

        it('takes back what is ticked, not what the text says', async () => {
            const page = listed()
            await text(page).setValue('AC-01 goes, AC-02 stays.')
            expect(ticks(page)).toEqual([false, true])
            await press(page, 'Run verify again')
            expect(sent().at(-1)![1]).toEqual({ draft: 'd-agreed', text: 'AC-01 goes, AC-02 stays.', take_back: ['AC-02'] })
            expect(boxes(page).every((b) => b.element.disabled)).toBe(true)
            await answered({ action: 'Load the page again.' })
            await boxes(page)[1].setValue(false)
            await press(page, 'Run verify again')
            expect(sent().at(-1)![1]).toMatchObject({ take_back: [] })
        })

        it('keeps the ticks of the person through a refusal, a refresh and a reload, until it is done', async () => {
            const page = listed()
            await boxes(page)[0].setValue(true)
            await boxes(page)[1].setValue(false)
            await press(page, 'Run verify again')
            await answered({ action: 'No agreement of that text waits.' })
            await page.setProps({ talk: about() })
            expect(ticks(page)).toEqual([true, false])
            page.unmount()
            const again = listed()
            expect(ticks(again)).toEqual([true, false])
            await press(again, 'Run verify again')
            await answered()
            again.unmount()
            expect(ticks(listed())).toEqual([false, true])
        })

        it('shows no list where the stage cannot run again', () => {
            expect(listed({ ask: 'The run is being cancelled.' }).find('.agreement fieldset').exists()).toBe(false)
        })
    })

    it('shows no list where nothing was accepted', () => {
        expect(held().find('.agreement fieldset').exists()).toBe(false)
    })

    it('can be discussed further or dropped', async () => {
        const page = held()
        await press(page, 'Drop it')
        expect(sent()).toEqual([['/projects/p/runs/r1/talk/drop', { draft: 'd-agreed' }]])
        await answered()
        await press(page, 'Discuss further')
        expect(bodies()).toEqual([['/projects/p/runs/r1/talk', { node: 'n2' }]])
        expect(chat(page).exists()).toBe(true)
        expect(page.find('.agreement').exists()).toBe(false)
    })

    it('is only asked about where the stage cannot run again', () => {
        const page = held({ ask: 'The run is being cancelled.' })
        expect(page.text()).toContain('It cannot be run again. The run is being cancelled.')
        expect(button(page, 'Run implement again')).toBeUndefined()
        expect(button(page, 'Drop it')).toBeDefined()
    })

    it('says why when the text cannot be read', () => {
        const unread = agreed({ note: 'The agreement cannot be read.', draft: { ...draft, text: '' } })
        const page = show({ run: { status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: unread })
        expect(page.find('.agreement').text()).toContain('The agreement cannot be read.')
        expect(button(page, 'Drop it')).toBeDefined()
    })

    it('shows the node it is about when another one stands there', () => {
        show({ run: { status: 'waiting', need: 'discussed' }, waiting: waiting(), talk: agreed(), node: node({ id: 'n1', stage: 'analyze' }) })
        expect(vi.mocked(router.get).mock.lastCall![1]).toEqual({ node: 'n2' })
    })
})

const gate: Gate = { digest: 'g1', documents: [{ kind: 'design', node: 'n7', text: '# Design', changes: null }], questions: [] }
const atGate = waiting({ need: 'gate', stage: 'design', node: 'n2', gate })
const designed: Partial<Run> = { class: 'T3', status: 'waiting', need: 'gate', stages: [brief('design', 'n7')] }
const fromTalk = agreed({ stage: 'design', node: 'n7', draft: { digest: 'd-agreed', text: 'Notes are searched too.', node: 'n7', stage: 'design', accepted: [] } })

describe('at a gate', () => {
    const atDesign = (given: Given = {}) => show({ run: designed, waiting: atGate, node: null, ...given })
    const remark = (page: Page) => page.find<HTMLTextAreaElement>('.dock textarea.remark')

    it('is discussed from the decision, on a tab of its own beside it', async () => {
        const page = atDesign()
        await open(page, 'Discuss the design')
        expect(bodies()).toEqual([['/projects/p/runs/r1/talk', { node: 'n7' }]])
        expect(chat(page).text()).toContain('Discussing design')
        expect(page.findAll('.run-tab').map((b) => [b.text(), b.attributes('aria-pressed')])).toEqual([
            ['Stages and journal', 'false'], ['Artifacts', 'false'], ['Conversation', 'true'], ['Your decision', 'false'],
        ])
    })

    it('has a button for each document of a T4 gate', () => {
        const three: Gate = {
            ...gate,
            documents: (['specification', 'alternatives', 'design'] as const).map((kind) => ({ kind, node: 'wrote-' + kind, text: kind, changes: null })),
        }
        const page = atDesign({ run: { ...designed, class: 'T4' }, waiting: { ...atGate, gate: three } })
        // In the order the documents are read above.
        expect(page.findAll('.discuss-gate button').map((b) => b.text())).toEqual(['Discuss the specification', 'Discuss the alternatives', 'Discuss the design'])
    })

    it('talks about the node that wrote the document, whatever ran since', async () => {
        const gateOf: Gate = { ...gate, documents: [{ kind: 'design', node: 'wrote-it', text: '# Design', changes: null }] }
        const page = atDesign({ waiting: { ...atGate, gate: gateOf } })
        await open(page, 'Discuss the design')
        expect(bodies()).toEqual([['/projects/p/runs/r1/talk', { node: 'wrote-it' }]])
    })

    it('puts what was agreed into the empty remark, and sends it back naming it', async () => {
        const page = atDesign({ talk: fromTalk })
        expect(remark(page).element.value).toBe('Notes are searched too.')
        expect(page.text()).toContain('From the conversation,')
        expect(page.find('.agreement').exists()).toBe(false)
        expect(page.text()).toContain('Approving drops what you agreed in the conversation.')
        expect(button(page, 'Approve the design')!.attributes('disabled')).toBeDefined()
        await because(page)
        await press(page, 'Send back to design')
        expect(sent()).toEqual([
            ['/projects/p/runs/r1/design-answer', { node: 'n2', stop: 3, digest: 'g1', choices: [], remark: 'Notes are searched too.', about: '', draft: 'd-agreed', cause: 'wrong_result' }],
        ])
    })

    it('never overwrites a remark without a yes', async () => {
        const page = atDesign()
        await remark(page).setValue('My remark.')
        await page.setProps({ talk: fromTalk })
        expect(remark(page).element.value).toBe('My remark.')
        expect(page.text()).toContain('You have a remark typed.')
        await press(page, 'Keep mine')
        expect(remark(page).element.value).toBe('My remark.')
        expect(page.text()).toContain('Sending back without it drops it.')
        await because(page)
        await press(page, 'Send back to design')
        expect(sent().at(-1)![1]).toMatchObject({ remark: 'My remark.', draft: '' })
    })

    it('replaces the remark after a yes', async () => {
        const page = atDesign()
        await remark(page).setValue('My remark.')
        await page.setProps({ talk: fromTalk })
        await press(page, 'Replace it')
        expect(remark(page).element.value).toBe('Notes are searched too.')
        await because(page)
        await press(page, 'Send back to design')
        expect(sent().at(-1)![1]).toMatchObject({ draft: 'd-agreed' })
    })

    it('is approved by its button alone, and no agreement goes with a yes', async () => {
        const page = atDesign({ talk: fromTalk })
        await page.findAll('.run-tab').find((b) => b.text() === 'Artifacts')!.trigger('click')
        await remark(page).setValue('')
        await press(page, 'Approve the design')
        expect(sent()).toEqual([['/projects/p/runs/r1/approve', { node: 'n2', stop: 3, digest: 'g1' }]])
    })
})

describe('what was done, in words', () => {
    const decided = (kind: string, choice: string, question = '', by = 'person') =>
        ({ at, by, stage: 'implement', kind, question, choice, reason: '', for: kind === 'agreement' ? 'abcdef0123' : '' })

    it('tells a hold for a conversation apart from a pause, and an agreement', () => {
        const pause = 'Hold the run while you talk about it?'
        const page = mount(History, {
            props: {
                entries: [
                    decided('pause', 'pause', pause), decided('pause', 'resume', 'Go on with the run?'),
                    decided('agreement', 'confirmed'), decided('agreement', 'dropped'),
                    decided('pause', 'pause', 'Pause the run?'), decided('pause', 'resume', 'Go on with the run?'),
                ],
            },
        })
        const rows = page.findAll('li').map((li) => li.find('span').text()).reverse()
        expect(rows[0]).toContain('held the run for a conversation')
        expect(rows[1]).toContain('let the run go on after the conversation')
        expect(rows[2]).toContain('confirmed what was agreed')
        expect(rows[3]).toContain('dropped what was agreed')
        expect(rows[4]).toContain('paused the run')
        expect(rows[5]).toContain('resumed the run')
        // Neither a digest nor a missing reason is said of them.
        for (const row of rows.slice(0, 4)) expect(row).not.toMatch(/No reason named|abcdef/)
    })

    it('says how a conversation ended, and never its name', () => {
        const stages = [brief('implement', 'n2')]
        const event = (type: string, reason: string, seq: number) => ({ seq, type, actor: 'person', reason, at, node: 'n2', attempt: '' })
        const rows = mount(JournalRaw, {
            props: {
                events: [
                    event('talk.started', 'k7f3', 1), event('decision.pause', 'k7f3', 2), event('talk.ended', 'k7f3 broken off', 3),
                    event('talk.drafted', 'k7f3 0a1b2c3d', 4), event('talk.ended', 'k7f3 ended', 5), event('talk.ended', 'k7f3 agreement', 6),
                    event('decision.agreement', '0a1b2c3d art-9', 7),
                ],
                stages, older: false, live: true,
            },
        }).findAll('.event-detail').map((d) => d.text()).reverse()
        expect(rows).toEqual([
            'implement', 'implement', 'implement, broke off', 'implement, an agreement written',
            'implement, nothing agreed', 'implement, an agreement written', 'implement',
        ])
    })
})
