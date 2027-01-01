import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import Artifact from './components/Artifact.vue'
import Dock from './components/Dock.vue'
import JournalRaw from './components/JournalRaw.vue'
import NodeAttempts from './components/NodeAttempts.vue'
import { duration } from './format'
import type { Attempt, Node, Stage, Waiting } from './types'

vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } }))

const executor = { runtime: 'claude-code', provider: 'anthropic', model: 'sonnet' }

describe('what a run waits for', () => {
    const said = (need: string, reason = need) => {
        const waiting: Waiting = { need, reason, stage: 'implement', questions: [], error: '', node: 'n', stop: 1, raised: '', higher: false }
        return mount(Dock, { props: { waiting, runClass: 'T1', busy: false } }).text()
    }

    it('is one plain sentence for each need, with no word said twice', () => {
        expect(said('question')).toContain('A question was asked at implement.')
        expect(said('circling')).toContain('implement has asked questions for the third time.')
        expect(said('class')).toContain('implement raised the class of the task.')
        expect(said('attempts')).toContain('No attempt is left at implement.')
        expect(said('verification')).toContain('The verification did not pass.')
        expect(said('unknown')).toContain('Nobody knows how the last attempt of implement ended.')
        expect(said('access')).toContain('The executor of implement cannot be reached as it is set up.')
        expect(said('attempts')).not.toMatch(/attempts: attempts|attempts\.\s*attempts/)
        expect(said('access', 'the login expired')).toContain('the login expired')
    })
})

describe('an attempt', () => {
    const show = (attempt: Partial<Attempt>) => {
        const one: Attempt = { id: 'a', number: 1, status: 'running', requested: executor, model: '', runtimeVersion: '', failure: null, unfinished: null, ...attempt }
        const node = { attempts: [one], sums: [], maxAttempts: 2 } as unknown as Node
        return mount(NodeAttempts, { props: { node } })
    }

    it('shows the unfinished change as text, and why there is none', () => {
        const kept = { id: '', kind: '', digest: 'sha256:1', size: 0, text: '+<b>half</b>', error: '', truncated: false, binary: false, gone: false, pull: null }
        const of = (over: Partial<typeof kept>) => show({ status: 'unknown', unfinished: { ...kept, ...over } }).find('details')
        expect(of({}).find('pre').text()).toBe('+<b>half</b>')
        expect(of({}).find('b').exists()).toBe(false)
        expect(of({ digest: '', text: '' }).text()).toContain('differed in nothing')
        expect(of({ error: 'The file was removed.', text: '' }).text()).toContain('The file was removed.')
        expect(of({ binary: true, text: '' }).text()).toContain('not UTF-8')
        expect(show({}).find('details').exists()).toBe(false)
    })

    it('shows the kept change as a patch that scrolls sideways within itself, by the keyboard too', () => {
        const unfinished = { id: '', kind: '', digest: 'sha256:1', size: 0, text: '+a', error: '', truncated: false, binary: false, gone: false, pull: null }
        const pre = show({ status: 'unknown', unfinished }).find('pre')
        expect(pre.classes()).toContain('patch')
        expect(pre.attributes('tabindex')).toBe('0')
    })

    it('that runs has not reported what runs it', () => {
        const page = show({})
        const pairs = page.findAll('dt').map((dt) => [dt.text(), dt.element.nextElementSibling!.textContent!.trim()])
        expect(pairs).toContainEqual(['Ran', 'not reported yet'])
        expect(page.text()).not.toContain('unknown')
    })

    it('that ended unknown says that Reel does not know how, in the colour of the unknown', () => {
        const page = show({ status: 'unknown', failure: { kind: 'unknown', message: '' } })
        const line = page.find('p.tone-unknown')
        expect(line.text()).toBe('Reel does not know how the attempt ended.')
        expect(page.find('p.tone-fail').exists()).toBe(false)
    })

    it('that was refused for a secret says which file and line', () => {
        const message = 'the artifact holds a secret: Anthropic key in domain/a_test.go line 42'
        const line = show({ status: 'failed', failure: { kind: 'validation', message } }).find('p.tone-fail')
        expect(line.text()).toContain(message)
    })

    it('that failed without a message leaves no colon behind', () => {
        expect(show({ status: 'failed', failure: { kind: 'no_result', message: '' } }).find('p.tone-fail').text()).toBe('no result')
    })
})

describe('the journal', () => {
    const stages = [{ name: 'implement', nodes: [{ id: 'n1', attempts: [{ id: 'a1', number: 1 }] }, { id: 'n2', attempts: [{ id: 'a2', number: 1 }] }] }] as unknown as Stage[]
    const row = (event: object) => {
        const full = { seq: 1, type: 'x', actor: 'reel', reason: '', at: '2026-01-01T12:00:00Z', node: '', attempt: '', ...event }
        return mount(JournalRaw, { props: { events: [full], stages, older: false, live: true } }).find('.event-detail').text()
    }

    it('says what an event is about, then why, and who only when nothing else is known', () => {
        expect(row({ node: 'n1', attempt: 'a1' })).toBe('implement, attempt 1')
        expect(row({ node: 'n1' })).toBe('implement')
        expect(row({ node: 'n1', reason: 'attempts' })).toBe('implement, attempts')
        expect(row({ reason: 'question' })).toBe('question')
        expect(row({})).toBe('reel')
    })

    it('names the round of a stage from its second node on', () => {
        expect(row({ node: 'n2' })).toBe('implement, round 2')
        expect(row({ node: 'n2', attempt: 'a2' })).toBe('implement, round 2, attempt 1')
        expect(row({ node: 'n2', reason: 'implement' })).toBe('implement, round 2')
    })
})

describe('small things said right', () => {
    it('calls under a second what it is', () => {
        expect(duration(0)).toBe('<1s')
        expect(duration(999)).toBe('<1s')
        expect(duration(1000)).toBe('1s')
    })

    it('says that a lost file is gone, and a changed one that it changed', () => {
        const show = (lost: boolean) =>
            mount(Artifact, {
                props: { artifact: { id: 'a', kind: 'report', digest: '01234567', size: 1, text: '', error: 'Why.', gone: lost, truncated: false, binary: false, pull: null } },
            }).find('h4').text()
        expect(show(true)).toBe('This file is gone')
        expect(show(false)).toBe('This file no longer matches its digest')
    })
})
