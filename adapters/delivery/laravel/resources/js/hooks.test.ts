import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import Dock from './components/Dock.vue'
import type { Waiting } from './types'

enableAutoUnmount(afterEach)

const stop: Waiting = {
    need: 'hooks', reason: 'hooks', stage: 'ship', node: 'n9', stop: 70, raised: '', higher: false, questions: [], error: '',
    hooks: [{ gate: 'ship', path: '<img src=x>.sh' }, { gate: 'ship', path: 'b.sh' }],
}
const dock = (waiting: Waiting = stop, busy = false) => mount(Dock, { props: { waiting, runClass: 'T2', busy }, attachTo: document.body })
const names = (page: ReturnType<typeof dock>) => page.findAll('button').map((b) => b.text())

describe('the stop at a script of the project', () => {
    it('names the scripts as text and offers to send back, run again, set aside or cancel', async () => {
        const page = dock()
        expect(page.text()).toContain('A script of the project refused at ship.')
        expect(page.text()).toContain('<img src=x>.sh')
        expect(page.find('img').exists()).toBe(false)
        expect(names(page)).toEqual(['Set aside', 'Set aside', 'Why is it sent back?', 'Send back to implement', 'Run again', 'Cancel the run'])
        await page.findAll('button')[4].trigger('click')
        expect(page.emitted('act')).toEqual([['repeat', { node: 'n9', stop: 70 }]])
    })

    it('sets one aside only with a reason', async () => {
        const page = dock()
        const field = page.findAll('input')[1]
        const button = () => page.findAll('button')[1]
        await field.setValue('  ')
        await field.trigger('keydown', { key: 'Enter' })
        expect(button().attributes('disabled')).toBeDefined()
        expect(page.emitted('act')).toBeUndefined()
        await field.setValue(' not today ')
        await button().trigger('click')
        expect(page.emitted('act')).toEqual([['waive', { node: 'n9', stop: 70, gate: 'ship', path: 'b.sh', reason: 'not today' }]])
    })

    it('keeps the buttons of a verification that did not pass', () => {
        expect(names(dock({ ...stop, need: 'verification', hooks: [{ gate: 'ready', path: 'a.sh' }] }))).toEqual([
            'Set aside', 'Why is it sent back?', 'Send back to implement', 'Verify again', 'Cancel the run',
        ])
        expect(names(dock({ ...stop, need: 'verification', hooks: [] }))).toEqual(['Why is it sent back?', 'Send back to implement', 'Verify again', 'Cancel the run'])
    })
})
