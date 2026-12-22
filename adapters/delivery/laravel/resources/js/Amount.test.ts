import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Amount from './components/Amount.vue'
import type { Sum } from './types'

const show = (sum: Partial<Sum>, narrow = false) =>
    mount(Amount, {
        props: { narrow, sum: { metric: 'tokens', unit: 'token', value: null, attempts: 1, missing: 0, running: 0, estimated: false, ...sum } },
    })
const text = (sum: Partial<Sum>, narrow = false) => show(sum, narrow).text()

describe('an amount', () => {
    it('reads "no data" when nothing is known, never zero', () => {
        const unknown = show({ missing: 1 })
        expect(unknown.text()).toBe('no data')
        expect(unknown.find('.nod').attributes('title')).toBe('Reel has no number for this')
    })

    it('says nothing while no attempt has finished, and when it does not apply', () => {
        expect(text({ attempts: 0 })).toBe('')
        expect(text({})).toBe('not applicable')
    })

    it('is never blank while an attempt runs', () => {
        expect(text({ attempts: 0, running: 1 })).toBe('not reported yet')
        expect(text({ attempts: 0, running: 1 }, true)).toBe('not reported yet')
        expect(text({ value: 37_900, attempts: 2, running: 1 })).toBe('37.9k so far')
        expect(text({ value: 37_900, attempts: 2, running: 1, missing: 1 })).toBe('37.9k so far, 1 attempt no data')
        expect(text({ attempts: 1, running: 1, missing: 1 })).toBe('no data so far')
        expect(text({ attempts: 1, running: 1 })).toBe('not reported yet')
    })

    it('says what a sum lacks', () => {
        expect(text({ value: 41_200, missing: 1, attempts: 3 })).toBe('41.2k, 1 attempt no data')
        expect(text({ value: 41_200, missing: 2, attempts: 3 })).toBe('41.2k, 2 attempts no data')
    })

    it('keeps the whole sentence in a narrow cell for who asks', () => {
        const cell = show({ value: 41_200, missing: 1, attempts: 2 }, true)
        expect(cell.text()).toBe('41.2k + ?')
        expect(cell.find('[title]').attributes('title')).toBe('41.2k, 1 attempt no data')
    })

    it('shows a measured zero as zero', () => {
        expect(text({ value: 0 })).toBe('0')
    })

    it('marks an estimate, and writes money as money', () => {
        expect(text({ metric: 'cost', unit: 'usd', value: 0.4215, estimated: true })).toBe('$0.42 estimated')
        expect(text({ metric: 'cost', unit: 'usd', value: 0.02, estimated: true, missing: 1, attempts: 2 })).toBe('$0.02 estimated, 1 attempt no data')
        expect(text({ metric: 'cost', unit: 'usd', value: 0.0012 })).toBe('under $0.01')
        expect(text({ value: 999 })).toBe('999')
        expect(text({ value: 2_000_000 })).toBe('2M')
        expect(text({ value: 999_999 })).toBe('1M')
    })
})
