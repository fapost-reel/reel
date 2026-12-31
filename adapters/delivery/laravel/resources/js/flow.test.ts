import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import RouteTable from './components/RouteTable.vue'
import RunArtifacts from './components/RunArtifacts.vue'
import { stepOf } from './route'
import type { Card } from './board'
import type { Node, NodeBrief, Outside, Review, Reviewer, Run, Stage, Waiting } from './types'

enableAutoUnmount(afterEach)
afterEach(() => localStorage.clear())

const at = (seconds: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, seconds)).toISOString()
const clock = Date.parse(at(60))
const executor = { runtime: 'claude-code', provider: 'subscription', model: 'sonnet' }
const node = (id: string, part: Partial<NodeBrief> = {}): NodeBrief => ({
    id, status: 'completed', from: '', wrote: 'change', waits: [], sums: [], maxAttempts: 1,
    attempts: [{ id: 'a-' + id, number: 1, status: 'completed', kind: '', sums: [], span: { from: at(0), to: at(10), open: false, outcome: 'completed' } }],
    ...part,
})
const running = (id: string) => node(id, {
    status: 'running', wrote: '',
    attempts: [{ id: 'a-' + id, number: 1, status: 'running', kind: '', sums: [], span: { from: at(40), to: at(60), open: true, outcome: '' } }],
})
const stage = (name: string, ...nodes: NodeBrief[]): Stage => ({ name, before: false, reads: [], writes: 'change', executor, nodes })
const table = (stages: Stage[], props: object = {}) => mount(RouteTable, { props: { stages, clock, ...props } })
type Table = ReturnType<typeof table>
const blocks = (page: Table) => page.findAll('.flow-block')
const kinds = ['done', 'coming', 'running', 'waiting', 'failed', 'unknown']
const states = (page: Table) => blocks(page).map((b) => b.classes().find((c) => kinds.includes(c)))

describe('the route as blocks', () => {
    it('tells what is behind, what goes on and what is to come, in words too', () => {
        const page = table([stage('analyze', node('n1')), stage('implement', running('n2')), stage('ship')])
        expect(states(page)).toEqual(['done', 'running', 'coming'])
        expect(blocks(page).map((b) => b.find('.flow-said').text())).toEqual(['10s', 'running 20s', 'Pending'])
        expect(page.findAll('.flow > li').map((l) => l.classes())).toEqual([['passed', 'leads'], [], []])
    })

    it('has one block for a stage gone through again, with the number of the round and the time of all', () => {
        const page = table([stage('implement', node('n1'), node('n2', { from: 'n1' }), node('n3', { from: 'n2' })), stage('ship')])
        expect(blocks(page)).toHaveLength(2)
        expect(blocks(page)[0].find('.flow-pass').text()).toMatch(/round\s*3/)
        expect(blocks(page)[0].find('.flow-said').text()).toBe('30s')
        expect(blocks(page)[1].find('.flow-pass').exists()).toBe(false)
    })

    it('shows the wait at the block the run is at, not at the one before it', () => {
        const wait = { from: at(20), to: at(60), open: true, outcome: '' }
        const stages = [stage('design', node('n1', { waits: [wait] })), stage('gate')]
        const page = table(stages, { step: { stage: 'gate', node: '', at: 2, kind: 'waiting' } })
        expect(states(page)).toEqual(['done', 'waiting'])
        expect(blocks(page).map((b) => b.find('.flow-said').text())).toEqual(['10s', 'waiting 40s'])
    })

    it('tells a failure', () => {
        const failed = node('n1', { status: 'failed', attempts: [{ id: 'a1', number: 1, status: 'failed', kind: '', sums: [], span: { from: at(0), to: at(10), open: false, outcome: 'failed' } }] })
        const page = table([stage('implement', failed)])
        expect(states(page)).toEqual(['failed'])
        expect(blocks(page)[0].find('.flow-said').text()).toBe('failed')
    })

    it('opens the newest pass, or a stage that has not started, and marks the one looked at', async () => {
        const page = table([stage('implement', node('n1'), node('n2')), stage('ship')], { node: 'n1' })
        expect(blocks(page).map((b) => b.classes('on'))).toEqual([true, false])
        for (const b of blocks(page)) await b.find('button').trigger('click')
        expect(page.emitted()).toMatchObject({ node: [['n2']], stage: [['ship']] })
    })

    it('says a stage outside Reel is so', () => {
        const outside: Outside[] = [{ name: 'qa', signal: 'person', wait: 4, span: { from: at(0), to: at(60), open: true, outcome: '' } }]
        const page = table([stage('ship', node('n1'))], { outside })
        const last = blocks(page)[1]
        expect(last.classes('outside')).toBe(true)
        expect(last.text()).toContain('outside Reel')
        expect(last.find('.flow-said').text()).toBe('waiting 1m 00s')
    })
})

describe('the bar over the route', () => {
    const stages = [stage('analyze', node('n1')), stage('implement', running('n2'))]
    const button = (page: Table, name: string) => page.findAll('.route-bar button').find((b) => b.text().includes(name))!

    it('folds the stages away and still says where the run is', async () => {
        const page = table(stages, { step: { stage: 'implement', node: 'n2', at: 2, kind: 'running' } })
        expect(button(page, 'Stages').text()).toContain('implement, 2 of 2')
        await button(page, 'Stages').trigger('click')
        expect(button(page, 'Stages').attributes('aria-expanded')).toBe('false')
        expect(button(page, 'Stages').text()).toContain('implement, 2 of 2')
        expect(blocks(page)).toHaveLength(0)
        expect(button(page, 'Flow')).toBeUndefined()
    })

    it('is remembered for the next run', async () => {
        const page = table(stages)
        await button(page, 'Timeline').trigger('click')
        expect(page.find('[role="table"]').exists()).toBe(true)
        expect(table(stages).find('[role="table"]').exists()).toBe(true)
    })
})

describe('the step a run is at', () => {
    const stages = [stage('analyze', node('n1')), stage('implement', running('n2')), stage('ship')]
    const step = (part: Partial<Run>, waiting: Partial<Waiting> | null = null) =>
        stepOf({ status: 'running', need: '', stages, ...part } as Run, waiting as Waiting | null)

    it('is the running stage, the stage of the wait, or none once the run is over', () => {
        expect(step({})).toEqual({ stage: 'implement', node: 'n2', at: 2, kind: 'running' })
        expect(step({ status: 'waiting', need: 'gate' }, { stage: 'ship', node: 'n2' })).toEqual({ stage: 'ship', node: '', at: 3, kind: 'waiting' })
        expect(step({ status: 'waiting', need: 'paused' }, { stage: 'ship', node: '' })?.kind).toBe('next')
        expect(step({ status: 'completed' })).toBeNull()
        expect(step({ status: 'cancelled' })).toBeNull()
    })
})

describe('the artifacts of a run', () => {
    const file = (id: string, kind: string) => ({ id, kind, digest: '0123456789', text: 'text of ' + id, error: '', gone: false, truncated: false, binary: false, size: 1, pull: null })
    const stages = [
        stage('analyze', node('n1', { wrote: 'analysis', given: [{ id: 'g1', kind: 'brief' }] })),
        stage('implement', node('n2', { given: [{ id: 'g2', kind: 'plan' }] }), node('n3')),
        stage('ship'),
    ]
    const show = (props: object = {}) =>
        mount(RunArtifacts, { props: { stages, node: null, gateKey: '', others: [{ item: 'task', name: 'Class and criteria' }], modelValue: 'task', ...props } })
    type Page = ReturnType<typeof show>
    const items = (page: Page, branch: number) => page.findAll('.arts-list > .arts-branch')[branch].findAll('.arts-item').map((b) => b.text().replace(/\s+/g, ' '))
    const pick = (page: Page, name: string) => page.findAll('.arts-item').find((b) => b.text().startsWith(name))!.trigger('click')

    it('are all listed: the brief with the task, and what the stages were given and made in order', () => {
        const page = show()
        expect(items(page, 0)).toEqual(['Brief', 'Class and criteria'])
        expect(items(page, 1)).toEqual(['Analysis analyze', 'Plan round 1', 'Change round 1', 'Change round 2'])
    })

    it('are read one at a time, and another node is asked for only when it is another', async () => {
        const page = show({ node: { id: 'n1', output: file('o1', 'analysis'), inputs: [file('g1', 'brief')] } as unknown as Node })
        await pick(page, 'Brief')
        expect(page.emitted('update:modelValue')).toEqual([['file:g1']])
        expect(page.emitted('node')).toBeUndefined()
        await pick(page, 'Plan')
        expect(page.emitted('update:modelValue')!.at(-1)).toEqual(['file:g2'])
        expect(page.emitted('node')).toEqual([['n2']])
        await page.setProps({ modelValue: 'file:g1' })
        expect(page.find('.arts-text').text()).toContain('text of g1')
        await page.setProps({ modelValue: 'node' })
        expect(page.find('.arts-text').text()).toContain('text of o1')
        // One on its way is not another's text.
        await page.setProps({ modelValue: 'file:g2' })
        expect(page.find('.arts-text').text()).toBe('Choose what to read.')
    })

    it('say there is nothing yet', () => {
        expect(show({ stages: [stage('analyze')], others: [] }).find('.arts-list').text()).toContain('Nothing yet.')
    })
})

describe('the rounds and the card at the stage outside', () => {
    const minute = 60_000
    const ago = (minutes: number) => new Date(clock - minutes * minute).toISOString()
    const open = (name: string, signal = 'person'): Outside => ({ name, signal, wait: 1, span: { from: ago(200), to: ago(0), open: true, outcome: '' } })
    const over = (name: string, signal = 'person'): Outside => ({ name, signal, wait: 1, span: { from: ago(200), to: ago(100), open: false, outcome: '' } })
    const idle = (name: string, signal = 'person'): Outside => ({ name, signal, wait: 0, span: null })
    const asked = (name: string, minutes: number, kind: Reviewer['kind'] = 'person'): Reviewer => ({
        name, kind, state: 'new', rounds: [{ verdict: '', reviewed: false, review: { from: ago(minutes), to: null, why: '' }, fixes: null }],
    })
    const answered = (name: string, minutes: number): Reviewer => ({
        name, kind: 'person', state: 'author', rounds: [{ verdict: 'changes_requested', reviewed: true, review: { from: ago(150), to: ago(minutes), why: '' }, fixes: { from: ago(minutes), to: null, why: '' } }],
    })
    const review = (reviewers: Reviewer[], more: Partial<Review> = {}): Review => ({ read: true, over: false, error: '', unread: '', unreadAt: null, rounds: 2, reviewers, ...more })
    const card = (more: Partial<Card> = {}): Card => ({ issue: 'FP-1', column: 'QA', byReel: false, at: null, instead: '', left: false, moving: '', order: '', ask: null, unread: '', unreadAt: null, unclear: false, ...more })
    const ship = [stage('ship', node('n1'))]
    const said = (outside: Outside[], more: object) => {
        const page = table(ship, { outside, completed: true, ...more })
        return Object.fromEntries(blocks(page).map((b) => [b.find('button').text(), b.findAll('.flow-more').map((m) => m.text())]))
    }

    it('says the rounds, whose turn it is and since when, by the one who waits longest', () => {
        expect(said([open('team-review', 'approved'), idle('qa')], { review: review([asked('ada', 20), asked('bo', 130), answered('cy', 65)]) }))
            .toEqual({ ship: [], 'team-review': ['2 rounds', 'ada and bo to review, 2h 10m', 'fixes awaited, 1h 05m'], qa: [] })
        expect(said([open('team-review', 'approved')], { review: review([asked('', 20, 'team')], { rounds: 1 }) })['team-review'])
            .toEqual(['1 round', 'a team GitHub does not name to review, 20m 00s'])
        expect(said([open('team-review', 'approved')], { review: review([asked('a', 1), asked('b', 2), asked('c', 3)]) })['team-review'][1]).toBe('3 to review, 3m 00s')
    })

    it('counts no bot, no unknown time as a number, and no time after the forge fell silent', () => {
        const lines = (r: Review) => said([open('team-review', 'approved')], { review: r })['team-review']
        expect(lines(review([asked('copilot', 20, 'bot')], { rounds: 0 }))).toEqual([])
        const untold = asked('ada', 0)
        untold.rounds[0].review = { from: null, to: null, why: 'untold' }
        expect(lines(review([untold], { rounds: 0 }))).toEqual(['ada to review, wait: no data'])
        // The longest wait is not known either while one of them is not.
        expect(lines(review([untold, asked('bo', 5)], { rounds: 0 }))).toEqual(['ada and bo to review, wait: no data'])
        expect(lines(review([asked('ada', 130)], { unread: 'no token', unreadAt: ago(120) }))[1]).toBe('ada to review, 10m 00s')
        expect(lines(review([asked('ada', 130)], { over: true }))).toEqual(['2 rounds'])
        expect(lines(review([], { read: false, rounds: 0 }))).toEqual([])
    })

    it('has the card at the stage the run is at, or came to last', () => {
        const stages = [over('team-review', 'approved'), open('qa'), idle('release')]
        expect(said(stages, { card: card(), review: review([], { over: true }) })).toEqual({ ship: [], 'team-review': ['2 rounds'], qa: ['card in QA'], release: [] })
        expect(said([over('team-review'), over('qa')], { card: card({ unread: 'no program', unreadAt: ago(5) }) })).toEqual({ ship: [], 'team-review': [], qa: ['card was in QA'] })
        expect(said([open('qa')], { card: card({ column: '' }) }).qa).toEqual([])
        expect(said([idle('qa')], { card: card() }).qa).toEqual([])
    })

    it('says the same on the timeline', () => {
        localStorage.setItem('reel.route.timed', 'yes')
        const page = table(ship, { outside: [open('team-review', 'approved')], completed: true, review: review([asked('ada', 20)]), card: card({ column: '<b>QA</b>' }) })
        const words = 'waiting outside for 3h 20m · 2 rounds · ada to review, 20m 00s · card in <b>QA</b>'
        expect(page.findAll('.clip-label').at(-1)!.text()).toBe(words)
        // Only such a row grows with its words.
        expect(page.findAll('.row.more')).toHaveLength(1)
        expect(page.findAll('.track .sr').at(-1)!.text()).toBe(words)
    })
})
