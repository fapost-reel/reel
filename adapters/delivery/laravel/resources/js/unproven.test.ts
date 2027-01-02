import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Dock from './components/Dock.vue'
import MergeAsk from './components/MergeAsk.vue'
import { forgeWords } from './forge'
import { what, why } from './history'
import { entries, text } from './journal'
import type { Intervention, JournalEvent, Stage, Waiting } from './types'

vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { get: vi.fn(), post: vi.fn(), visit: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)
beforeEach(() => void vi.stubGlobal('fetch', () => new Promise(() => {})))
afterEach(() => vi.unstubAllGlobals())

const waiting: Waiting = { need: 'verification', reason: 'verification', stage: 'verify', error: '', node: 'n1', stop: 7, raised: '', higher: false, questions: [], unproven: [], advice: '', ports: false }
const show = (over: Partial<Waiting>) =>
    mount(Dock, { props: { waiting: { ...waiting, ...over }, runClass: 'T1', busy: false, address: '/projects/p/runs/r' } })
const primary = (page: ReturnType<typeof show>) => page.findAll('button.primary').map((b) => b.text())

describe('a stop for what could not be proven here', () => {
    const unproven = {
        reason: 'not proven here: the page: no browser here. To prove it here, open the ports.',
        unproven: [{ what: 'the page', why: 'no browser here' }],
        advice: 'To prove it here, open this Mac\'s ports in the project\'s settings, Access of checks, then press "Verify again": go: tests.',
        ports: true,
    }

    it('says it is not proven, lists what, and offers to verify again', () => {
        const page = show(unproven)
        const words = page.text()
        expect(words).toContain('The work could not be proven here.')
        expect(words).toContain('the page')
        expect(words).toContain('no browser here')
        expect(words).toContain('Access of checks')
        expect(words).toContain('withdrawn in "Discuss"')
        expect(words).not.toContain('did not pass')
        expect(words.split('no browser here')).toHaveLength(2)
        expect(page.find('a[href="/projects/p/settings"]').exists()).toBe(true)
        expect(primary(page)).toEqual(['Verify again'])
    })

    it('has no link to the settings where no port is at stake', () => {
        expect(show({ ...unproven, ports: false }).find('a').exists()).toBe(false)
    })

    it('leaves an ordinary failure as it was', () => {
        const page = show({})
        expect(page.text()).toContain('The verification did not pass.')
        expect(page.text()).not.toContain('proven')
        expect(primary(page)).toEqual(['Send back to implement'])
    })
})

const discuss = Object.values(import.meta.glob<string>('../../../../../domain/process/defaults/discuss.md', { query: '?raw', import: 'default', eager: true }))[0]

describe('accepting a criterion at that stop', () => {
    const open = { reason: 'not proven here: a; b.', unproven: [{ what: 'AC-01', why: 'no browser' }, { what: 'AC-02', why: 'no port' }] }
    const accept = (page: ReturnType<typeof show>) => page.findAll('button').filter((b) => b.text() === 'Enough for me, I accept')

    it('offers it for each, with a reason that is not required', async () => {
        const page = show(open)
        expect(accept(page)).toHaveLength(2)
        await accept(page)[0].trigger('click')
        await page.findAll('input[placeholder="Why it is enough (optional)"]')[1].setValue(' seen ')
        await accept(page)[1].trigger('click')
        expect(page.emitted('act')).toEqual([
            ['criterion', { node: 'n1', stop: 7, what: 'AC-01', remark: '' }],
            ['criterion', { node: 'n1', stop: 7, what: 'AC-02', remark: 'seen' }],
        ])
        expect(primary(page)).toEqual(['Verify again'])
    })

    it('says what was accepted, and keeps what was typed for another', async () => {
        const page = show(open)
        await page.findAll('input[placeholder="Why it is enough (optional)"]')[1].setValue('seen')
        const words = 'Proven well enough for me, I accept it.'
        await page.setProps({ waiting: { ...waiting, ...open, unproven: [{ ...open.unproven[0], accepted: true, words }, open.unproven[1]] } })
        expect(page.text()).toContain('You accepted this.')
        expect(page.text()).toContain(words)
        expect(accept(page)).toHaveLength(1)
        expect((page.find('input[placeholder="Why it is enough (optional)"]').element as HTMLInputElement).value).toBe('seen')
    })

    it('is told in the history as taken back, never as an acceptance', () => {
        const entry = { kind: 'criterion', question: 'Take the acceptance back?', choice: 'AC-01', reason: '' } as Intervention
        expect(what(entry, forgeWords())).toBe('took back the acceptance of “AC-01”')
        expect(why(entry)).toBe('')
        expect(what({ ...entry, question: 'Accept it as proven?' }, forgeWords())).toBe('accepted “AC-01” as proven')
    })

    // The page sends a person to "Discuss" for what it cannot do itself, so the instruction of that
    // conversation has to know it.
    it('promises nothing the conversation does not know', () => {
        const words = show(open).text()
        for (const [onThePage, told] of [[/I accept/, /accept a criterion/i], [/withdrawn in "Discuss"/, /withdraw a criterion/i]]) {
            expect(words).toMatch(onThePage)
            expect(discuss).toMatch(told)
        }
    })
})

describe('the journal of a stage that could not prove the work', () => {
    const headline = (result: 'unproven' | 'failed', waits?: string[], after: Partial<JournalEvent>[] = []) => {
        const event = { seq: 1, type: 'artifact.published', actor: 'reel', reason: 'verification', at: '2026-01-01T12:00:00Z', node: 'h', attempt: '', result, checks: 'passed', waits } as JournalEvent
        const stage = { name: 'verify', nodes: [{ id: 'h', status: 'completed', attempts: [] }] } as unknown as Stage
        const [one] = entries([event, ...after.map((over, i) => ({ seq: i + 2, type: 'artifact.published', actor: 'reel', at: event.at, node: 'h', attempt: '', ...over }) as JournalEvent)], { stages: [stage], history: [], root: '/w', repairs: 2, forge: forgeWords() }).slice(-1)
        return { words: text(one.parts), tone: one.tone }
    }

    it('says it is not proven, and tells no failed check', () => {
        expect(headline('unproven').words).toBe('verify: not proven here')
        expect(headline('unproven').tone).not.toBe('fail')
        expect(headline('failed').tone).toBe('fail')
    })

    it('goes on saying so once a person has accepted a criterion', () => {
        expect(headline('unproven', undefined, [{ actor: 'person', reason: 'answers' }]).words).toBe('verify: not proven here')
    })

    it('says which check it waits for where nothing else is open', () => {
        const one = headline('unproven', ['checks'])
        expect(one.words).toBe('verify: waits for the check checks of the pull request')
        expect(one.tone).not.toBe('fail')
    })
})

describe('what waits for a check of the pull request', () => {
    const asked = { commit: 'c'.repeat(40), number: 7, url: '', version: { known: true, file: '', old: '', new: '' }, updated: false }

    it('is named in the question about the merge', () => {
        const page = mount(MergeAsk, { props: { busy: false, asked: { ...asked, left: ['go: tests'], proven: [{ what: 'AC-02', check: 'checks' }] } } })
        expect(page.text()).toContain('AC-02: proven by the check checks')
    })

    it('names what could not be proven here, and what could not run', () => {
        const page = mount(MergeAsk, { props: { busy: false, asked: { ...asked, unproven: [{ what: 'AC-02: the sum', left: 'go: tests' }] } } })
        expect(page.text()).toContain('Not proven here')
        expect(page.text()).toContain('AC-02: the sum. By the agent’s word it rests on go: tests, which could not run here')
    })

    it('names the tests for macOS alone, and claims nothing of CI', () => {
        const page = mount(MergeAsk, { props: { busy: false, asked: { ...asked, macOnly: ['example.com/x/cmd/bar: TestA'] } } })
        expect(page.text()).toContain('example.com/x/cmd/bar: TestA')
        expect(page.text()).toContain('Reel does not know whether CI ran them.')
    })

    it('waits at its verification where the level was lowered, and verifies again first', () => {
        const page = show({ stage: 'verify', lowered: true, reason: 'the level is commit now' })
        expect(page.text()).toContain('The work could not be proven here.')
        expect(page.text()).toContain('the level is commit now')
        expect(primary(page)).toEqual(['Verify again'])
    })
})
