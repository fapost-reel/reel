import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import Dock from './components/Dock.vue'
import Findings from './components/Findings.vue'
import { rows } from './route'
import type { Finding, Waiting } from './types'

enableAutoUnmount(afterEach)

const one = (part: Partial<Finding>): Finding => ({
    id: 'F1', severity: 'P1', status: 'open', where: 'src/a.go:1', summary: 'it breaks', reason: '', round: 1, blocks: true, ...part,
})
const list = [
    one({ id: 'F2', summary: '<img src=x onerror=alert(1)>', reason: '<script>alert(2)</script>' }),
    one({ id: 'F1', severity: 'P3', status: 'deferred', where: '-', summary: 'a nit', round: 0, blocks: false }),
    one({ id: 'F3', status: 'closed', blocks: false, round: 2 }),
]

describe('the findings of a run', () => {
    const table = (waits: boolean) => mount(Findings, { props: { findings: list, waits } })
    const shown = (waits = true) => table(waits).findAll('.finding')

    it('are a row each, in the order given, as text and never as markup', () => {
        const page = table(true)
        expect(page.find('h2').text()).toBe('Findings')
        const got = page.findAll('.finding')
        expect(got.map((r) => r.find('.finding-id').text())).toEqual(['F2', 'F1', 'F3'])
        for (const text of ['P1', 'Open', 'src/a.go:1', '<img src=x onerror=alert(1)>', '<script>alert(2)</script>', 'found in review 1']) expect(got[0].text()).toContain(text)
        expect(got[1].text()).toContain('Deferred')
        expect(got[1].text()).not.toContain('found in review')
        expect(got[2].text()).toContain('Closed')
        expect(page.find('img').exists()).toBe(false)
        expect(page.find('script').exists()).toBe(false)
    })

    it('colour only what blocks, and only while the run waits for it', () => {
        const toned = (r: ReturnType<typeof shown>[number]) => r.find('.status').classes()
        expect(toned(shown()[0])).toContain('tone-wait')
        for (const r of shown().slice(1)) expect(toned(r)).not.toContain('tone-wait')
        expect(toned(shown(false)[0])).not.toContain('tone-wait')
        expect(shown()[2].html()).not.toContain('tone-ok')
    })
})

const stop: Waiting = {
    need: 'review', reason: 'review', stage: 're-review', node: 'n9', stop: 70, raised: '', higher: false, reReview: true, questions: [], error: '',
}
const dock = (waiting: Waiting = stop, findings = list, busy = false) =>
    mount(Dock, { props: { waiting, runClass: 'T2', busy, findings }, attachTo: document.body })
const names = (page: ReturnType<typeof dock>) => page.findAll('button').map((b) => b.text())
const dismiss = (page: ReturnType<typeof dock>) => page.findAll('button').find((b) => b.text() === 'Dismiss')!

describe('the stop at a review of a run that repairs', () => {
    it('says the repairs did not settle it, and offers to send back, dismiss or cancel', () => {
        const page = dock()
        expect(page.text()).toContain('two repairs did not settle it')
        expect(names(page)).toEqual(['Dismiss', 'Why is it sent back?', 'Send back to implement', 'Cancel the run'])
        expect(page.findAll('button')[2].classes()).toContain('primary')
        for (const text of ['F2', 'P1', 'src/a.go:1', '<img src=x onerror=alert(1)>']) expect(page.text()).toContain(text)
        expect(page.text()).not.toContain('a nit')
        expect(page.find('img').exists()).toBe(false)
    })

    it('dismisses only with a reason, by Enter or the button, and not by a digit', async () => {
        const page = dock()
        const field = page.find('input')
        expect(dismiss(page).attributes('disabled')).toBeDefined()
        await field.setValue('   ')
        await field.trigger('keydown', { key: 'Enter' })
        await field.trigger('keydown', { key: '1' })
        expect(page.emitted('act')).toBeUndefined()
        await field.setValue('it cannot happen')
        expect(dismiss(page).attributes('disabled')).toBeUndefined()
        await field.trigger('keydown', { key: 'Enter' })
        await dismiss(page).trigger('click')
        const sent = ['dismiss', { node: 'n9', stop: 70, finding: 'F2', reason: 'it cannot happen' }]
        expect(page.emitted('act')).toEqual([sent, sent])
        await page.setProps({ busy: true })
        expect(dismiss(page).attributes('disabled')).toBeDefined()
        await field.trigger('keydown', { key: 'Enter' })
        expect(page.emitted('act')).toHaveLength(2)
    })

    it('keeps a typed reason through a refresh of the same stop, and forgets it at another', async () => {
        const page = dock()
        await page.find('input').setValue('half written')
        await page.setProps({ waiting: { ...stop }, findings: list.map((f) => ({ ...f })) })
        expect((page.find('input').element as HTMLInputElement).value).toBe('half written')
        await page.setProps({ waiting: { ...stop, stop: 71 } })
        expect((page.find('input').element as HTMLInputElement).value).toBe('')
    })

    it('shows the run going in circles as the reason, and an old run keeps its three buttons', () => {
        const stuck = 'Nothing in the task\'s own files changed since repair 2: the last fix was undone or never written.'
        expect(dock({ ...stop, reason: stuck }).text()).toContain(stuck)
        const old = dock({ ...stop, reReview: false }, [])
        expect(names(old)).toEqual(['Why is it sent back?', 'Send back to implement', 'Review again', 'Cancel the run'])
        expect(old.text()).toContain('A review found a P0 or a P1.')
        expect(old.text()).not.toContain('two repairs')
    })

    it('says that a stage goes in circles rather than that no attempt is left', () => {
        const reason = 'going in circles: implement refused three times the same way: the change is empty'
        const page = dock({ ...stop, need: 'attempts', stage: 'implement', reason }, [])
        expect(page.text()).toContain(reason)
        expect(page.text()).not.toContain('No attempt is left')
        expect(names(page)).toEqual(['Repeat', 'Cancel the run'])
    })

    it('says whose commit stops a resolution and what to do, and offers no repeat', () => {
        const reason = "somebody else's commit: abc123 is in the branch of pull request 7, so the resolution was not sent over it. Settle the conflict by hand"
        const page = dock({ ...stop, need: 'attempts', stage: 'ship', reason }, [])
        expect(page.text()).toContain(reason)
        expect(page.text()).not.toContain('No attempt is left')
        expect(names(page)).toEqual(['Cancel the run'])
    })
})

// The reader of a repair grows out of no node, so its second reading is told by its place.
describe('the rows of a repeated reader of repairs', () => {
    it('are numbered by their place from the second on', () => {
        const node = (id: string) => ({ id, status: 'completed', from: '', wrote: 'review', attempts: [], waits: [], sums: [], maxAttempts: 2 })
        const stage = { name: 're-review', reads: [], writes: 'review', executor: { runtime: '', provider: '', model: '' }, nodes: [node('a'), node('b')] }
        expect(rows([stage], 0).rows.map((r) => r.note)).toEqual(['', 'round 2'])
    })
})
