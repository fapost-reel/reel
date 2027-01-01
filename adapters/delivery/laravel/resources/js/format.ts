import type { Sum } from './types'

/** Ends a count with "k" or "M" from a thousand up. */
export function count(value: number): string {
    const short = (v: number) => v.toFixed(1).replace(/\.0$/, '')
    if (value < 1000) return String(Math.round(value))
    if (value < 999_950) return short(value / 1000) + 'k'
    return short(value / 1_000_000) + 'M'
}

export function money(value: number): string {
    if (value === 0) return '$0'
    return value < 0.01 ? 'under $0.01' : '$' + value.toFixed(2)
}

export const figure = (sum: Sum, value: number) => (sum.unit === 'usd' ? money(value) : count(value))

export const attempts = (n: number) => n + (n === 1 ? ' attempt' : ' attempts')

export function duration(ms: number): string {
    if (ms < 1000) return '<1s'
    const seconds = Math.floor(ms / 1000)
    const [h, m, s] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    const two = (n: number) => String(n).padStart(2, '0')
    if (h > 0) return h + 'h ' + two(m) + 'm'
    return m > 0 ? m + 'm ' + two(s) + 's' : s + 's'
}

/** How long ago, in one unit, as the list of runs has room for. */
export function age(from: string, now: number): string {
    const minutes = Math.floor((now - Date.parse(from)) / 60_000)
    if (minutes < 1) return 'now'
    if (minutes < 60) return minutes + 'm'
    return minutes < 1440 ? Math.floor(minutes / 60) + 'h' : Math.floor(minutes / 1440) + 'd'
}

export function time(at: string | number): string {
    return new Date(at).toLocaleTimeString('en-GB')
}

export function minutes(at: number): string {
    return new Date(at).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
}

const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

/** A day without a country's order of numbers: "22 Dec". */
export function day(at: string | number): string {
    const d = new Date(at)
    return d.getDate() + ' ' + months[d.getMonth()]
}

/** The day a token was saved. It may be years ago, so a day alone would not say which. */
export const savedOn = (at: string) => day(at) + ' ' + new Date(at).getFullYear()

const labels: Record<string, string> = {
    tokens: 'Tokens',
    'tokens.input': 'Input tokens',
    'tokens.output': 'Output tokens',
    'tokens.cache_read': 'Cache read',
    'tokens.cache_write': 'Cache write',
    cost: 'Cost',
}
export const metricLabel = (metric: string) => labels[metric] ?? metric

/** When Reel tries again by itself, as the end of a sentence. */
export function tries(again: string, now: string): string {
    if (Date.parse(again) <= Date.parse(now)) return 'now, or once the run under way ends'
    return 'at ' + (day(again) === day(now) ? minutes(Date.parse(again)) : moment(again))
}

export const moment = (at: string | number) => day(at) + ', ' + minutes(new Date(at).getTime())

export const words = (value: string) => value.replaceAll('_', ' ')

export const named = (e: { runtime: string; provider: string; model: string }) =>
    [e.runtime, e.provider, e.model].filter(Boolean).join(' / ')

/** What ran an attempt, as far as it has said. One still at work has not reported it yet. */
export function ran(a: { status: string; model: string; runtimeVersion: string; requested?: { runtime: string } }): string {
    if (a.requested?.runtime === 'reel') return 'by Reel itself, with no model'

    const later = a.status === 'running' || a.status === 'scheduled'
    if (later && !a.model && !a.runtimeVersion) return 'not reported yet'
    const or = (value: string) => value || (later ? 'not reported yet' : 'unknown')
    return (a.model || (later ? 'model not reported yet' : 'unknown model')) + ', runtime ' + or(a.runtimeVersion)
}
