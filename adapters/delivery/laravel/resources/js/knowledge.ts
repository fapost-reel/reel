// What a person decides about in a project's knowledge: what the handler answers, the words for it,
// and the marks that wait to be sent.
import type { ForgeWords } from './forge'
import { shallowRef } from 'vue'
import type { Said } from './status'
import type { Level } from './types'

export type Verdict = 'accept' | 'reject' | 'reviewed' | 'edit'
export type SetState = 'sending' | 'waiting' | 'merged' | 'opened' | 'pushed' | 'kept' | 'failed'

export interface Held {
    set: string
    verdict: Verdict
    state: SetState
    underWay: boolean
    reason: string
    url: string
    number: number
    branch: string
}

export interface Doc {
    path: string
    id: string
    type: string
    title: string
    domain: string
    domains: string[]
    link: boolean
    source: string
    state: string
    text: string
    linked: string
    old: string
    hadOld: boolean
    binds: { glob: string; count: number; files: string[] }[]
    total: number
    replaces: string
    shown: string
    verdicts: Verdict[]
    why: string
    held: Held | null
}

/** A document in force, to be read and its text to be edited. */
export interface Kept extends Pick<Doc, 'path' | 'id' | 'type' | 'title' | 'domains' | 'text' | 'source' | 'state' | 'linked' | 'binds' | 'total' | 'shown' | 'held'> {
    /** The front matter as the text begins with it, which no edit touches. */
    head: string
    /** Why its text cannot be edited here, "" when it can. */
    fixed: string
}

export interface Read {
    error: string
    stale: boolean
    /** Origin is of no forge Reel knows: why the branch is stale. */
    noForge: boolean
    why: string
    underWay: boolean
    level: Level
    holding: string[]
    docs: Doc[]
    /** The documents in force. */
    kept: Kept[]
}

/** The last set of decisions, as the page's own props have it. */
export interface SentSet {
    id: string
    state: SetState
    underWay: boolean
    reason: string
    url: string
    number: number
    branch: string
    command: string
    at: string
    changedAt: string
    decisions: { id: string; path: string; verdict: Verdict; shown: string }[]
}

export const kinds: Record<string, string> = { adr: 'Decision', convention: 'Convention', feature: 'Feature', domain: 'Domain overview', glossary: 'Glossary', rule: 'Rules' }
export const kind = (d: Doc) => kinds[d.type] ?? d.type

export const files = (n: number) => n + (n === 1 ? ' file' : ' files')
export const decisions = (n: number) => n + (n === 1 ? ' decision' : ' decisions')

/** An address that is no web address is not followed. */
export const link = (url: string) => (url.startsWith('https://') ? url : '')

export function groups(docs: Doc[]) {
    const proposed = docs.filter((d) => !d.link)
    const domains = [...new Set(proposed.map((d) => d.domain))].filter(Boolean).sort()
    return [
        ...domains.map((name) => ({ name, docs: proposed.filter((d) => d.domain === name) })),
        { name: 'Whole project', docs: proposed.filter((d) => !d.domain) },
        { name: 'Linked files that changed', docs: docs.filter((d) => d.link) },
    ].filter((g) => g.docs.length)
}

const root = '.ai/knowledge/'
const folders: Record<string, string> = { adr: 'Decisions', conventions: 'Conventions', features: 'Features', domains: 'Domains' }

/** The documents in force as a tree: those of the whole project, then a shelf for each folder. The newest decision comes first. */
export function shelves(docs: Kept[]) {
    const folder = (d: Kept) => d.path.replace(root, '').split('/').slice(0, -1)[0] ?? ''
    const names = [...new Set(docs.map(folder))].filter(Boolean).sort()
    return {
        top: docs.filter((d) => !folder(d)),
        shelves: names.map((name) => {
            const of = docs.filter((d) => folder(d) === name)
            return { name: folders[name] ?? name, docs: name === 'adr' ? of.reverse() : of.sort((a, b) => a.title.localeCompare(b.title)) }
        }),
    }
}

// A domain has one place for each of these, so a rejected one is not proposed again.
const pack = (d: Doc) => ['domain', 'glossary', 'rule'].includes(d.type)
const refusal = (d: Doc) => (pack(d) ? 'Not this domain' : 'Reject')

export function choices(d: Doc): { to: Verdict; label: string; short?: string; means: string }[] {
    const all: { to: Verdict; label: string; short?: string; means: string }[] = d.link
        ? [
              { to: 'reviewed', label: 'Keep the link', short: 'Keep', means: 'The new text becomes the approved one.' },
              { to: 'reject', label: 'Drop the link', short: 'Drop', means: 'No stage is given the file any more. The file itself stays.' },
          ]
        : [
              { to: 'accept', label: 'Accept', means: 'It is in force for every run that starts after this is merged.' },
              {
                  to: 'reject',
                  label: refusal(d),
                  means: pack(d)
                      ? `“Not this domain” says that ${d.domain || 'the project'} needs no ${kind(d).toLowerCase()}, not that the draft is poor: there is one place for it, and no other can be proposed later. If the draft is nearly right, leave it undecided and have it changed.`
                      : 'No stage is given it. The file stays, marked as rejected, so that nobody proposes the same again.',
              },
          ]
    return all.filter((c) => d.verdicts.includes(c.to))
}

/** The same in one line, for the bar; the whole of it is on the button and in the document. */
export function meansInShort(d: Doc, to: Verdict | undefined): string {
    if (d.link || !pack(d) || to === 'accept') return means(d, to)
    return means(d, to) && `“Not this domain” means no ${kind(d).toLowerCase()} for ${d.domain || 'the project'}, now or later.`
}

/** What the choice made means; before one, what cannot be taken back. */
export function means(d: Doc, to: Verdict | undefined): string {
    const offered = choices(d)
    const chosen = offered.find((c) => c.to === to)
    return chosen?.means ?? (!d.link && pack(d) ? (offered.find((c) => c.to === 'reject')?.means ?? '') : '')
}

const said = (icon: Said['icon'], label: string, tone: Said['tone'] = 'plain'): Said => ({ icon, label, tone })
const notMerged: Record<Verdict, string> = { accept: 'Accepted', reject: 'Rejected', reviewed: 'Kept', edit: 'Edited' }

/** How a document stands in the list. */
export function standing(d: Doc, held: Held | null, mark: Mark | undefined, again: boolean): Said {
    if (mark) {
        if (mark.verdict === 'reject') return said('cancelled', d.link ? 'Drop' : refusal(d))
        return said('completed', mark.verdict === 'accept' ? 'Accept' : 'Keep')
    }
    if (held) return said('pause', (d.link && held.verdict === 'reject' ? 'Dropped' : notMerged[held.verdict]) + ', not merged', 'quiet')
    return again ? said('ready', 'Read it again') : said('pending', 'Undecided', 'quiet')
}

/** What a yes does at each level. */
export const sends = ({ service, request }: ForgeWords): Record<Level, string> => ({
    ask: 'Goes as far as the project allows.',
    commit: 'Stays a commit in your repository.',
    branch: `One branch on ${service}, no ${request}.`,
    pull_request: `One ${request}, you merge it.`,
    merge: `One ${request}, merged once checks pass.`,
})

export interface Mark {
    verdict: Verdict
    /** The fingerprint of the text the person was shown when they marked it. */
    shown: string
    /** The earlier set it passes over because the person asked to decide again, "" for none. */
    again: string
}
export type Marks = Record<string, Mark>

export type Fell = 'gone' | 'changed' | 'held' | 'verdict'
export interface Fallen {
    path: string
    why: Fell
}
export const fell: Record<Fell, string> = {
    gone: 'it is not there any more',
    changed: 'it was changed',
    held: 'an earlier set decided it',
    verdict: 'it can no longer be decided that way',
}

/** The one rule for marks: which of them a new reading leaves, and why each other one fell. */
export function settle(marks: Marks, docs: Doc[], held: (d: Doc) => Held | null) {
    const kept: Marks = {}
    const fallen: Fallen[] = []
    for (const [path, mark] of Object.entries(marks)) {
        const d = docs.find((d) => d.path === path)
        const by = d && held(d)
        const why: Fell | '' = !d
            ? 'gone'
            : d.shown !== mark.shown
              ? 'changed'
              : by && by.set !== mark.again
                ? 'held'
                : !d.verdicts.includes(mark.verdict)
                  ? 'verdict'
                  : ''
        if (why) fallen.push({ path, why })
        else kept[path] = mark
    }
    return { kept, fallen }
}

/** What a person wrote over the text of a document in force, until it is that text or they discard it. */
export interface Draft {
    text: string
    /** The fingerprint of the text it was begun from, or last compared with. */
    shown: string
    /** The earlier set it passes over because the person asked to edit again, "" for none. */
    again: string
}
export type Drafts = Record<string, Draft>

/** The text of a document that an edit changes. */
export const editable = (d: Kept) => d.text.slice(d.head.length)

/** The one rule for drafts: whether one can be sent as the document stands, or why it cannot. */
export function stands(draft: Pick<Draft, 'shown' | 'again'>, d: Kept | undefined): 'ready' | 'changed' | 'held' | 'gone' {
    if (!d || d.fixed) return 'gone'
    if (d.held && d.held.set !== draft.again) return 'held'
    return d.shown === draft.shown ? 'ready' : 'changed'
}

/** What a sent edit calls its document: one of the whole project has no id. */
export const called = (d: { id: string; path: string }) => d.id || d.path.replace(root, '')

/** Something of the person's for each document of a project, kept in the tab: the page reloads by itself when Reel restarts. */
function useKept<T extends object>(key: string, needs: (keyof T)[]) {
    const read = (): Record<string, T> => {
        try {
            const kept = JSON.parse(sessionStorage.getItem(key) ?? '{}') as Record<string, Partial<T> | null>
            return Object.fromEntries(Object.entries(kept).filter((e): e is [string, T] => needs.every((name) => typeof e[1]?.[name] === 'string')))
        } catch {
            // No storage, or something else under this name: nothing is kept.
            return {}
        }
    }
    const all = shallowRef(read())

    // At once: the page may be gone or reloaded before the next tick.
    function set(next: Record<string, T>) {
        all.value = next
        try {
            if (Object.keys(next).length) sessionStorage.setItem(key, JSON.stringify(next))
            else sessionStorage.removeItem(key)
        } catch {
            // Without storage it lasts as long as the page does.
        }
    }

    return { all, set }
}

export const useMarks = (project: string) => useKept<Mark>('reel.knowledge.' + project, ['verdict', 'shown', 'again'])
export const useDrafts = (project: string) => useKept<Draft>('reel.knowledge.edits.' + project, ['text', 'shown', 'again'])
