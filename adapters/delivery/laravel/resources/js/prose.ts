// The Markdown of the project's documents as parts to read. Only what such documents use is known; all
// else stays the text it is, and nothing of it ever becomes markup.

export type Span =
    | { kind: 'text' | 'code' | 'strong' | 'em'; text: string }
    | { kind: 'link'; text: string; to: string }

export interface Item {
    spans: Span[]
    /** What stands under it: lists, code and further paragraphs. */
    under: Part[]
}

export type Part =
    | { kind: 'heading'; level: number; spans: Span[] }
    | { kind: 'text'; spans: Span[] }
    | { kind: 'list'; ordered: boolean; from: number; items: Item[] }
    | { kind: 'code'; text: string }
    | { kind: 'quote'; under: Part[] }
    | { kind: 'table'; head: Span[][]; rows: Span[][][] }
    | { kind: 'rule' }

/** The text under the front matter. */
export const body = (text: string) => text.replace(/^---\r?\n[\s\S]*?\n---[ \t]*(\r?\n|$)/, '')

const inline = /(`+)(.+?)\1(?!`)|\*\*(.+?)\*\*|\*(?![\s*])([^*]+?)\*|\[([^\]]+)\]\(([^()\s]+(?:\([^()\s]*\)[^()\s]*)*)\)|<(https:\/\/[^\s>]+)>/g

export function spans(text: string): Span[] {
    const out: Span[] = []
    let at = 0
    for (const m of text.matchAll(inline)) {
        if (m.index > at) out.push({ kind: 'text', text: text.slice(at, m.index) })
        at = m.index + m[0].length
        if (m[2] !== undefined) out.push({ kind: 'code', text: m[2] })
        else if (m[3] !== undefined) out.push({ kind: 'strong', text: m[3].replaceAll('`', '') })
        else if (m[4] !== undefined) out.push({ kind: 'em', text: m[4].replaceAll('`', '') })
        else out.push({ kind: 'link', text: (m[5] ?? m[7]!).replaceAll('`', ''), to: m[6] ?? m[7]! })
    }
    if (at < text.length) out.push({ kind: 'text', text: text.slice(at) })
    return out
}

const heading = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/
const fence = /^\s*(```+|~~~+)/
const bullet = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/
const rule = /^ {0,3}([-*_])(\s*\1){2,}\s*$/
const quote = /^ {0,3}>\s?/
const divider = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/
const blank = (line: string | undefined) => !line?.trim()
const indent = (line: string) => line.length - line.trimStart().length

/** The cells of a row: a bar in code or after a backslash does not part two of them. */
function cells(line: string): Span[][] {
    const inner = line.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '')
    return (inner.match(/(?:\\\||`[^`]*`|[^|])+|(?<=\|)(?=\|)/g) ?? []).map((c) => spans(c.trim().replaceAll('\\|', '|')))
}

const isTable = (lines: string[], i: number) => !!lines[i]?.includes('|') && !!lines[i + 1]?.includes('-') && !!lines[i + 1]?.includes('|') && divider.test(lines[i + 1]!)
/** Whether a line begins something else than the paragraph before it. */
const begins = (lines: string[], i: number) => [heading, fence, bullet, rule, quote].some((r) => r.test(lines[i]!)) || isTable(lines, i)

export function parts(text: string): Part[] {
    return read(text.replaceAll('\r\n', '\n').replaceAll('\t', '    ').split('\n'))
}

function read(lines: string[]): Part[] {
    const out: Part[] = []
    for (let i = 0; i < lines.length; ) {
        const line = lines[i]!
        const title = heading.exec(line)
        const mark = fence.exec(line)?.[1]
        if (blank(line)) i++
        else if (title) {
            out.push({ kind: 'heading', level: title[1]!.length, spans: spans(title[2]!) })
            i++
        } else if (mark) {
            const by = indent(line)
            const code: string[] = []
            for (i++; i < lines.length && !lines[i]!.trim().startsWith(mark); i++) code.push(lines[i]!.slice(Math.min(by, indent(lines[i]!))))
            out.push({ kind: 'code', text: code.join('\n') })
            i++
        } else if (rule.test(line)) {
            out.push({ kind: 'rule' })
            i++
        } else if (quote.test(line)) {
            const inner: string[] = []
            for (; i < lines.length && quote.test(lines[i]!); i++) inner.push(lines[i]!.replace(quote, ''))
            out.push({ kind: 'quote', under: read(inner) })
        } else if (isTable(lines, i)) {
            const head = cells(line)
            const rows: Span[][][] = []
            for (i += 2; i < lines.length && lines[i]!.includes('|'); i++) rows.push(cells(lines[i]!))
            out.push({ kind: 'table', head, rows })
        } else if (bullet.test(line)) {
            const [part, next] = list(lines, i)
            out.push(part)
            i = next
        } else {
            const words = [line.trim()]
            for (i++; i < lines.length && !blank(lines[i]) && !begins(lines, i); i++) words.push(lines[i]!.trim())
            out.push({ kind: 'text', spans: spans(words.join(' ')) })
        }
    }
    return out
}

function list(lines: string[], i: number): [Part, number] {
    const first = bullet.exec(lines[i]!)!
    const at = first[1]!.length
    const numbered = (m: RegExpExecArray) => /\d/.test(m[2]!)
    const items: Item[] = []
    while (i < lines.length) {
        const m = bullet.exec(lines[i]!)
        // Another mark at the same place is another list.
        if (!m || m[1]!.length < at || m[1]!.length > at + 1 || numbered(m) !== numbered(first) || rule.test(lines[i]!)) break
        const words = [m[3]!]
        for (i++; i < lines.length && !blank(lines[i]) && !begins(lines, i); i++) words.push(lines[i]!.trim())
        // All that is set in further than the mark belongs to the item, blank lines between included.
        const under: string[] = []
        for (; i < lines.length; i++) {
            if (!blank(lines[i]) ? indent(lines[i]!) <= at + 1 : blank(lines[i + 1]) || indent(lines[i + 1]!) <= at + 1) break
            under.push(lines[i]!)
        }
        const by = Math.min(...under.filter((l) => !blank(l)).map(indent))
        items.push({ spans: spans(words.join(' ')), under: read(under.map((l) => l.slice(by))) })
        while (blank(lines[i]) && i < lines.length && bullet.test(lines[i + 1] ?? '')) i++
    }
    return [{ kind: 'list', ordered: numbered(first), from: parseInt(first[2]!) || 1, items }, i]
}
