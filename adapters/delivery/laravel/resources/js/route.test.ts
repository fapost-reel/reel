import { describe, expect, it } from 'vitest'
import { rows } from './route'
import type { NodeBrief, RouteAttempt, Stage, Sum } from './types'

const at = (seconds: number) => new Date(Date.UTC(2026, 0, 1, 12, 0, seconds)).toISOString()
const sum: Sum = { metric: 'tokens', unit: 'token', value: 100, attempts: 1, missing: 0, running: 0, estimated: false }
const attempt = (id: string, number = 1): RouteAttempt => ({
    id, number, status: 'completed', kind: '', sums: [sum], span: { from: at(0), to: at(10), open: false, outcome: 'completed' },
})
const node = (id: string, part: Partial<NodeBrief> = {}): NodeBrief => ({
    id, status: 'completed', from: '', wrote: 'change', attempts: [], waits: [], sums: [], maxAttempts: 2, ...part,
})
const stage = (...nodes: NodeBrief[]): Stage => ({
    name: 'implement', reads: [], writes: 'change', executor: { runtime: '', provider: '', model: '' }, nodes,
})
const of = (...nodes: NodeBrief[]) => rows([stage(...nodes)], Date.parse(at(60))).rows

describe('the rows of a stage', () => {
    it('are one for each node of a single attempt, which carries its time and tokens', () => {
        const once = (id: string) => node(id, { attempts: [attempt('a-' + id)], sums: [sum] })
        const got = of(once('n1'), once('n2'))
        expect(got.map((r) => r.key)).toEqual(['n1', 'n2'])
        for (const row of got) expect([row.ms, row.tokens]).toEqual([10000, sum])
    })

    it('are the node and each attempt where there were two', () => {
        const got = of(node('n1', { attempts: [attempt('a1'), attempt('a2', 2)] }))
        expect(got.map((r) => r.key)).toEqual(['n1', 'a1', 'a2'])
        expect(got.map((r) => r.attempt?.number)).toEqual([undefined, 1, 2])
    })

    it('say the round from the second node on, and that it came after an answer', () => {
        const got = of(node('n1', { wrote: 'questions' }), node('n2', { from: 'n1' }), node('n3', { from: 'n2' }))
        expect(got.map((r) => r.note)).toEqual(['', 'round 2, answered', 'round 3'])
    })

    it('say nothing of a first node that grew from a node of another stage or run', () => {
        expect(of(node('n1', { from: 'gone' })).map((r) => r.note)).toEqual([''])
    })
})
