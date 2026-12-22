// Where the bars of a route stand. Times are in milliseconds of the server's clock.
import { day, minutes, moment, time } from './format'
import type { Span } from './types'

export type BarKind = 'done' | 'running' | 'failed' | 'waiting' | 'unknown'

export interface Bar {
    /** Where the bar starts and how wide it is, in percent of the scale. */
    left: number
    width: number
    kind: BarKind
    /** How long it took, or null when nobody knows. */
    ms: number | null
}

export interface Scale {
    from: number
    to: number
    /** The time between two ticks. */
    step: number
    ticks: { at: number; left: number }[]
}

/** The narrowest a bar is drawn, so that a very short attempt is still seen. */
const narrowest = 0.6
const second = 1000
const minute = 60 * second
const hour = 60 * minute
const steps = [10 * second, 30 * second, minute, 2 * minute, 5 * minute, 10 * minute, 15 * minute, 30 * minute,
    hour, 2 * hour, 4 * hour, 6 * hour, 12 * hour, 24 * hour]

/** An open span ends now; no span ends before it began. */
function ends(span: Span, now: number): number {
    return Math.max(Date.parse(span.from), span.open ? now : Date.parse(span.to))
}

export function duration(span: Span, now: number): number | null {
    // For an unknown outcome the end is when Reel learned of it.
    if (span.outcome === 'unknown') return null
    return ends(span, now) - Date.parse(span.from)
}

export function scale(spans: Span[], now: number): Scale | null {
    if (spans.length === 0) return null
    const first = Math.min(...spans.map((s) => Date.parse(s.from)))
    const last = Math.max(...spans.map((s) => ends(s, now)))
    // Room after the last bar for its label.
    const length = Math.max(last - first, minute) * 1.15
    const step = steps.find((s) => length / s <= 6) ?? Math.ceil(length / (6 * 24 * hour)) * 24 * hour
    const from = Math.floor(first / step) * step
    const to = from + Math.ceil((first + length - from) / step) * step
    const ticks = []
    for (let at = from; at < to; at += step) {
        ticks.push({ at, left: ((at - from) / (to - from)) * 100 })
    }
    return { from, to, step, ticks }
}

const kinds: Record<string, BarKind> = { failed: 'failed', unknown: 'unknown' }

export function bar(on: Scale, span: Span | null, wait: boolean, now: number): Bar | null {
    if (!span) return null
    const percent = (at: number) => ((at - on.from) / (on.to - on.from)) * 100
    const start = percent(Date.parse(span.from))
    const width = Math.min(100, Math.max(narrowest, percent(ends(span, now)) - start))
    const kind = wait ? 'waiting' : span.open ? 'running' : (kinds[span.outcome] ?? 'done')
    return { left: Math.max(0, Math.min(start, 100 - width)), width, kind, ms: duration(span, now) }
}

/** About how wide a text of the labels' size is, in px. */
const textWidth = (text: string) => text.length * 6.5 + 8

export interface Place {
    side: 'after' | 'before'
    /** The edge of the bars the words stand at, in percent of the scale. */
    at: number
}

/** Where the words of a row fit without covering a bar, or null when nowhere. */
export function labelPlace(bars: Bar[], text: string, track: number): Place | null {
    if (bars.length === 0) return null
    const width = (textWidth(text) / track) * 100
    const first = Math.min(...bars.map((b) => b.left))
    const last = Math.max(...bars.map((b) => b.left + b.width))
    if (last + width <= 100) return { side: 'after', at: last }
    return first >= width ? { side: 'before', at: first } : null
}

function tickText(at: number, on: Scale): string {
    if (on.step >= 24 * hour) return day(at)
    if (day(on.from) !== day(on.to - 1)) return moment(at)
    return on.step < minute ? time(at) : minutes(at)
}

/** The ticks that have room for their words on a track of this many px. */
export function tickLabels(on: Scale, track: number): { at: number; left: number; text: string }[] {
    const all = on.ticks.map((t) => ({ ...t, text: tickText(t.at, on) }))
    const width = Math.max(...all.map((t) => textWidth(t.text)))
    const every = Math.max(1, Math.ceil(width / (track * (all.length > 1 ? all[1].left / 100 : 1))))
    return all.filter((t, i) => i % every === 0 && (i === 0 || (t.left / 100) * track + textWidth(t.text) <= track))
}
