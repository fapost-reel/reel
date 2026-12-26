import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Dock from './components/Dock.vue'
import MergeAsk from './components/MergeAsk.vue'
import { forgeWords } from './forge'
import { entries, text } from './journal'
import type { JournalEvent, Stage, Waiting } from './types'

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
        expect(words).toContain('Say so in "Discuss"')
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

describe('the journal of a stage that could not prove the work', () => {
    const headline = (result: 'unproven' | 'failed', waits?: string[]) => {
        const event = { seq: 1, type: 'artifact.published', actor: 'reel', reason: 'verification', at: '2026-01-01T12:00:00Z', node: 'h', attempt: '', result, checks: 'passed', waits } as JournalEvent
        const stage = { name: 'verify', nodes: [{ id: 'h', status: 'completed', attempts: [] }] } as unknown as Stage
        const [one] = entries([event], { stages: [stage], history: [], root: '/w', repairs: 2, forge: forgeWords() }).slice(-1)
        return { words: text(one.parts), tone: one.tone }
    }

    it('says it is not proven, and tells no failed check', () => {
        expect(headline('unproven').words).toBe('verify: not proven here')
        expect(headline('unproven').tone).not.toBe('fail')
        expect(headline('failed').tone).toBe('fail')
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

    it('waits at its verification where the level was lowered, and verifies again first', () => {
        const page = show({ stage: 'verify', lowered: true, reason: 'the level is commit now' })
        expect(page.text()).toContain('The work could not be proven here.')
        expect(page.text()).toContain('the level is commit now')
        expect(primary(page)).toEqual(['Verify again'])
    })
})
