import type { JournalPart } from './types'

export interface Message {
    project: string
    run: string
    seq: number
}

export type State = 'connecting' | 'live' | 'reconnecting' | 'restarted'
/** What to ask for again: everything of the run on the page, or only what stands around it. */
export type Part = 'run' | 'frame'

export interface Handlers {
    message(m: Message): void
    subscribed(): void
    status(status: string): void
}

/** The connection as the rules need it, so that they can be tested without a browser. */
export interface Source {
    listen(handlers: Handlers): () => void
    /** The status the page answers with; rejects when nobody answers. */
    probe(): Promise<number>
    reconnect(): void
    /** Loads the page anew, or leaves it while a person is typing there. */
    restart(): void
}

export interface Page {
    /** The run on the page, or "" when the page is about no single run. */
    run(): string
    /** How long messages gather before one request, for a page that is dear to read; settle without it. */
    pause?: number
    /** Resolves to false when the answer did not come. */
    reload(part: Part): Promise<boolean>
    state(state: State): void
}

export interface Held {
    run: string
    events: JournalPart['events']
    older: boolean
    cursor: number
}

/** A burst of messages is one request. */
const settle = 100
/** How long the connection may stay down before the page is asked whether it still lets in. */
const patience = 3000
const again = 3000
const afterRestart = 10_000

/**
 * The rules of following a project: ask again for what a message names, say when the connection
 * is lost, and never show old data as fresh. Returns what stops it.
 */
export function follow(source: Source, page: Page): () => void {
    let state: State = 'connecting'
    let subscribed = false
    /** How many subscriptions there have been: an answer speaks only for the one it was asked under. */
    let subscriptions = 0
    let ever = false
    let refused = false
    let stopped = false
    let wanted: Part | null = null
    let asking = false
    let settling: ReturnType<typeof setTimeout> | undefined
    let probing: ReturnType<typeof setTimeout> | undefined

    function become(next: State) {
        if (next !== state) page.state((state = next))
    }

    function probeIn(delay: number) {
        probing ??= setTimeout(probe, delay)
    }

    function calm() {
        clearTimeout(probing)
        probing = undefined
    }

    function down(delay: number) {
        if (state !== 'restarted') become('reconnecting')
        probeIn(delay)
    }

    // The socket library gives up after a restart of the daemon, so the page asks for itself.
    async function probe() {
        let status: number | null = null
        try {
            status = await source.probe()
        } catch {
            // Nobody answers: the daemon is down or starting.
        }
        probing = undefined
        if (stopped || state === 'live') return
        if (status === 401) {
            become('restarted')
            probeIn(afterRestart)
            return
        }
        // 503 is a build that is starting and not yet told to work: a page loaded now would be its
        // one line of text, so it counts as nobody answering.
        if (status === null || status === 503) {
            probeIn(again)
            return
        }
        // It lets in again, but this page belongs to the start before: its keys are stale.
        if (state === 'restarted' || refused) {
            source.restart()
            probeIn(again)
            return
        }
        // A request already on its way is waited for, not joined by another.
        if (!subscribed) source.reconnect()
        else if (!asking) ask('run')
        probeIn(again)
    }

    function ask(part: Part, after = settle) {
        wanted = wanted === 'run' ? 'run' : part
        if (!asking) settling ??= setTimeout(flush, after)
    }

    async function flush() {
        settling = undefined
        const part = wanted
        if (!part) return
        wanted = null
        asking = true
        const under = subscriptions
        const answered = await page.reload(part)
        asking = false
        if (stopped) return
        if (!answered) {
            wanted = null
            down(patience)
            return
        }
        if (subscribed && under === subscriptions) {
            become('live')
            calm()
        }
        if (wanted) ask(wanted, page.pause)
    }

    const leave = source.listen({
        message(m) {
            const run = page.run()
            ask(run === '' || m.run === '' || m.run === run ? 'run' : 'frame', page.pause)
        },
        subscribed() {
            subscribed = ever = true
            refused = false
            subscriptions++
            // Whatever happened before the subscription took effect was told to nobody, so the
            // page is not live, and goes on asking, until the answer to this is here.
            probeIn(patience)
            ask('run')
        },
        status(status) {
            // "connected" is not yet listening; the first "connecting" is no loss.
            if (status === 'connected' || (status === 'connecting' && !ever)) return
            subscribed = false
            // Refused while the page lets in: the daemon started again and was opened anew
            // before this page asked, so its keys are stale.
            if (status === 'refused') refused = true
            down(status === 'failed' ? 0 : patience)
        },
    })
    // A first connection that never comes says nothing by itself.
    probeIn(patience)

    return () => {
        stopped = true
        clearTimeout(settling)
        calm()
        leave()
    }
}

/** The journal as the page holds it, after another answer. */
export function merge(held: Held | null, part: JournalPart): Held {
    const fresh = { run: part.run, events: part.events, older: part.older, cursor: part.cursor }
    if (!held || held.run !== part.run) return fresh
    if (part.before > 0) {
        // Older events that no longer adjoin what is held would leave a gap.
        if (part.before !== held.events[0]?.seq) return held
        return { ...held, events: [...part.events, ...held.events], older: part.older }
    }
    const last = held.events.at(-1)?.seq ?? 0
    if (part.replaced || (part.older && (part.events[0]?.seq ?? 0) > last)) return { ...fresh, older: true }
    return {
        run: held.run,
        events: [...held.events, ...part.events.filter((e) => e.seq > last)],
        older: held.older,
        cursor: Math.max(held.cursor, part.cursor),
    }
}
