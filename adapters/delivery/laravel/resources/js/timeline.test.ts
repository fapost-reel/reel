import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, reactive } from 'vue'
import { useClock } from './clock'
import { bar, duration, labelPlace, scale, tickLabels, type Bar } from './timeline'
import type { Span } from './types'

const start = Date.UTC(2026, 0, 1, 12, 0, 0)
const at = (seconds: number) => new Date(start + seconds * 1000).toISOString()
const span = (from: number, to: number, outcome = 'completed'): Span => ({ from: at(from), to: at(to), open: false, outcome })
const open = (from: number): Span => ({ from: at(from), to: at(from), open: true, outcome: '' })

function drawn(spans: Span[], now: number, wait = false): Bar[] {
    const s = scale(spans, now)!
    return spans.map((one) => bar(s, one, wait, now)!)
}

describe('the time of a route', () => {
    it('grows an open bar with the clock and leaves a finished one', () => {
        const spans = [span(0, 60), open(60)]
        expect(duration(spans[1], start + 90_000)).toBe(30_000)
        expect(duration(spans[1], start + 120_000)).toBe(60_000)
        expect(duration(spans[0], start + 120_000)).toBe(60_000)
        const [, running] = drawn(spans, start + 120_000)
        expect(running.kind).toBe('running')
        expect(running.width).toBeGreaterThan(30)
    })

    it('draws an unknown outcome dashed and gives it no duration', () => {
        const [unknown] = drawn([span(0, 60, 'unknown')], start + 600_000)
        expect(unknown).toMatchObject({ kind: 'unknown', ms: null })
    })

    it('tells a failure, a wait and a cancelled attempt apart', () => {
        expect(drawn([span(0, 60, 'failed')], start)[0].kind).toBe('failed')
        expect(drawn([span(0, 60, 'cancelled')], start)[0].kind).toBe('done')
        expect(drawn([span(0, 60, '')], start, true)[0].kind).toBe('waiting')
        expect(drawn([open(0)], start + 60_000, true)[0].kind).toBe('waiting')
    })

    it('keeps a very short attempt visible and has no bar for one without a span', () => {
        const [short] = drawn([span(0, 0), span(0, 36_000)], start)
        expect(short.width).toBeGreaterThanOrEqual(0.6)
        expect(bar(scale([span(0, 60)], start)!, null, false, start)).toBeNull()
        expect(scale([], start)).toBeNull()
    })

    it('keeps every bar and tick inside the scale', () => {
        for (const spans of [[span(0, 1)], [span(7, 7)], [span(0, 100), open(100_000)], [span(3599, 3601), span(90_000, 90_000)]]) {
            const now = start + 200_000_000
            const s = scale(spans, now)!
            for (const b of drawn(spans, now)) {
                expect(b.left).toBeGreaterThanOrEqual(0)
                expect(b.left + b.width).toBeLessThanOrEqual(100.0001)
            }
            expect(s.ticks.length).toBeGreaterThan(0)
            expect(s.ticks.length).toBeLessThanOrEqual(8)
            for (const tick of s.ticks) expect(tick.left >= 0 && tick.left < 100).toBe(true)
        }
    })

    it('gives nothing negative when the clock of the server is behind a start', () => {
        const [behind] = drawn([open(100)], start)
        expect(behind.ms).toBe(0)
        expect(behind.left).toBeGreaterThanOrEqual(0)
    })
})

describe('the clock of the page', () => {
    beforeEach(() => vi.useFakeTimers())
    afterEach(() => vi.useRealTimers())

    it('runs from the server time, stands still when the connection is lost, and takes a newer answer', async () => {
        const page = reactive({ now: at(0), going: true })
        let clock!: { value: number }
        const shown = mount(
            defineComponent(() => {
                clock = useClock(() => page.now, () => page.going)
                return () => h('p')
            }),
        )
        await vi.advanceTimersByTimeAsync(5000)
        expect(clock.value).toBe(start + 5000)
        page.going = false
        await vi.advanceTimersByTimeAsync(60_000)
        expect(clock.value).toBe(start + 5000)
        page.now = at(100)
        page.going = true
        await vi.advanceTimersByTimeAsync(2000)
        expect(clock.value).toBe(start + 102_000)
        shown.unmount()
        expect(vi.getTimerCount()).toBe(0)
    })
})

describe('the words on the bars and the axis', () => {
    const b = (left: number, width: number): Bar => ({ left, width, kind: 'waiting', ms: 1 })

    it('stand after the last bar, before the first one, or nowhere, and never on a bar', () => {
        expect(labelPlace([b(10, 20)], 'waiting 51s', 600)).toEqual({ side: 'after', at: 30 })
        expect(labelPlace([b(40, 20), b(70, 30)], 'waiting 51s', 600)).toEqual({ side: 'before', at: 40 })
        expect(labelPlace([b(5, 40), b(60, 40)], 'waiting 51s', 600)).toBeNull()
        // The last bar drawn need not reach furthest.
        expect(labelPlace([b(50, 50), b(20, 10)], 'failed', 600)).toEqual({ side: 'before', at: 20 })
        expect(labelPlace([], 'failed', 600)).toBeNull()
    })

    const local = (day: number, hour: number, minute = 0, second = 0) => new Date(2026, 11, day, hour, minute, second).getTime()
    const axis = (from: number, to: number, width = 900) => {
        const span = { from: new Date(from).toISOString(), to: new Date(to).toISOString(), open: false, outcome: 'completed' }
        return tickLabels(scale([span], to)!, width).map((t) => t.text)
    }

    it('show seconds under a minute between ticks, and the date over more than one day', () => {
        const short = axis(local(22, 20, 36), local(22, 20, 36, 40))
        expect(short.every((t) => /^\d\d:\d\d:\d\d$/.test(t))).toBe(true)
        expect(new Set(short).size).toBe(short.length)
        expect(axis(local(22, 20, 0), local(22, 21, 0)).every((t) => /^\d\d:\d\d$/.test(t))).toBe(true)
        expect(axis(local(22, 20, 0), local(23, 6, 0))[0]).toMatch(/^22 Dec, \d\d:\d\d$/)
        const week = axis(local(1, 12), local(20, 12))
        expect(week.every((t) => /^\d+ Dec$/.test(t))).toBe(true)
    })

    it('leave room between each other on a narrow track', () => {
        const wide = axis(local(22, 20, 0), local(22, 21, 0), 900)
        const narrow = axis(local(22, 20, 0), local(22, 21, 0), 160)
        expect(narrow.length).toBeLessThan(wide.length)
        expect(narrow.length).toBeGreaterThan(0)
    })
})

it('the words beside a bar stand in the row, whatever other parts of the page are styled', () => {
    const style = document.createElement('style')
    style.textContent = Object.values(import.meta.glob<string>('../css/{route,scripts}.css', { query: '?raw', import: 'default', eager: true })).join('\n')
    const label = document.createElement('span')
    label.className = 'clip-label running after'
    document.head.append(style)
    document.body.append(label)
    const { paddingTop, paddingLeft, borderBottomStyle } = getComputedStyle(label)
    style.remove()
    label.remove()
    expect(paddingLeft).toBe('8px')
    expect(paddingTop || '0px').toBe('0px')
    expect(borderBottomStyle || 'none').toBe('none')
})
