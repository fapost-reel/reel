import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import RunStatus from './components/RunStatus.vue'
import type { Run } from './types'

const at = (seconds: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, seconds)).toISOString()

// A refresh of what stands around the run brings a newer time without the run's own figures.
describe('the figures of a run', () => {
    it('grow from the time the run was read, not from the last refresh around it', () => {
        const run = {
            status: 'running', reason: '', evaluation: 'not_verified', acceptance: '', sums: [], readAt: at(0), stages: [{ nodes: [{ attempts: [{ span: { from: at(0), to: at(0), open: true, outcome: '' } }] }] }],
            times: { workMs: 10_000, waitingMs: 0, running: true, unknown: 0 },
        } as unknown as Run
        const line = mount(RunStatus, { props: { run, clock: Date.parse(at(60)) } })
        expect(line.text()).toContain('1m 10s')
    })

    it('show no work before any attempt has started: nobody measured any', () => {
        const run = {
            status: 'ready', reason: '', evaluation: 'not_verified', acceptance: '', sums: [], readAt: at(0),
            stages: [{ nodes: [{ attempts: [{ span: null }] }] }], times: { workMs: 0, waitingMs: 0, running: false, unknown: 0 },
        } as unknown as Run
        const line = mount(RunStatus, { props: { run, clock: Date.parse(at(60)) } })
        expect(line.find('.metrics').text()).not.toContain('<1s')
        expect(line.find('.metrics').text()).toContain('Worknone')
    })
})
