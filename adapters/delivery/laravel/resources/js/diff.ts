// The difference of two versions of a small text file, line by line.

export interface Line {
    kind: 'same' | 'add' | 'del' | 'gap'
    text: string
    /** The file ends here without a line break. */
    open?: boolean
}

// A line keeps its break, so that a last line that gains one is shown as changed.
const lines = (text: string) => text.match(/[^\n]*\n|[^\n]+$/g) ?? []

const line = (kind: Line['kind'], raw: string): Line =>
    raw.endsWith('\n') ? { kind, text: raw.slice(0, -1) } : { kind, text: raw, open: true }

/** Every line of both, what was removed before what took its place. */
function all(old: string, next: string): Line[] {
    const a = lines(old)
    const b = lines(next)
    const shorter = Math.min(a.length, b.length)
    let head = 0
    while (head < shorter && a[head] === b[head]) head++
    let tail = 0
    while (tail < shorter - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) tail++
    const same = (raw: string) => line('same', raw)
    return [...a.slice(0, head).map(same), ...between(a.slice(head, a.length - tail), b.slice(head, b.length - tail)), ...a.slice(a.length - tail).map(same)]
}

/** How many pairs of lines are compared: the table of more would hold the page up. */
const pairs = 4_000_000

/** The lines between the first and the last that differ. Of too many, all that went stands before all that came. */
function between(a: string[], b: string[]): Line[] {
    if (a.length * b.length > pairs) return [...a.map((raw) => line('del', raw)), ...b.map((raw) => line('add', raw))]
    // The length of the longest common run of lines from each pair of places on.
    const common = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0))
    for (let i = a.length - 1; i >= 0; i--)
        for (let j = b.length - 1; j >= 0; j--)
            common[i]![j] = a[i] === b[j] ? common[i + 1]![j + 1]! + 1 : Math.max(common[i + 1]![j]!, common[i]![j + 1]!)
    const out: Line[] = []
    let i = 0
    let j = 0
    while (i < a.length || j < b.length) {
        if (i < a.length && j < b.length && a[i] === b[j]) {
            out.push(line('same', a[i]!))
            i++
            j++
        } else if (i < a.length && (j === b.length || common[i + 1]![j]! >= common[i]![j + 1]!)) out.push(line('del', a[i++]!))
        else out.push(line('add', b[j++]!))
    }
    return out
}

/**
 * The lines of one file's patch as git prints them, from its first "@@" on. The mark is the first
 * character alone: what follows is the file's own, a "--" or a "@@" of it too.
 */
export function ready(patch: string): Line[] {
    const out: Line[] = []
    for (const raw of lines(patch)) {
        const text = raw.replace(/\n$/, '')
        const from = /^@@ -(\d+)/.exec(text)
        if (from) {
            if (out.length || Number(from[1]) > 1) out.push({ kind: 'gap', text: '' })
        } else if (text.startsWith('\\')) {
            const last = out.at(-1)
            if (last) last.open = true
        } else out.push({ kind: text[0] === '+' ? 'add' : text[0] === '-' ? 'del' : 'same', text: text.slice(1) })
    }
    return out
}

/** The changed lines with some unchanged ones around them; "gap" stands for what is left out. */
export function diff(old: string, next: string, around = 3): Line[] {
    const full = all(old, next)
    const near = full.map((_, at) => full.slice(Math.max(0, at - around), at + around + 1).some((l) => l.kind !== 'same'))
    const out: Line[] = []
    full.forEach((l, at) => {
        if (near[at]) out.push(l)
        else if (out.at(-1)?.kind !== 'gap') out.push({ kind: 'gap', text: '' })
    })
    return out
}
