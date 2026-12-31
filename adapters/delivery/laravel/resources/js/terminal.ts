// The channel to one agent's terminal: a socket, and what has become of it. Nothing here knows the
// form, so a conversation at a stage can use the same
// (adr-20261222-interactive-nodes-run-in-a-terminal-inside-reel). There is no reconnect by itself. For
// a dialog about a new task and a conversation about a step one socket is one agent: closing it stops
// the agent. A conversation about a project lives in the daemon, so closing its socket only leaves it;
// the daemon says when another tab took it ("taken") or when it let the page go ("detached").
import { ref } from 'vue'

export type TerminalState = 'none' | 'opening' | 'working' | 'lost' | 'ended' | 'failed' | 'broken-off' | 'taken' | 'detached'

/** What the daemon gave for one terminal, or why it gave none. */
export interface Ticket {
    id: string
    error: string
    /** The name of the conversation, under which an image is pasted into it. */
    talk?: string
    /** The view the conversation has: whether it hides what the agent writes between its answers. */
    short?: boolean
}

/** The types of image the daemon lays for an agent. */
const images = ['image/png', 'image/jpeg', 'image/gif', 'image/webp']

/** A frame of input is at most this, so that a big paste stays under the daemon's limit of a frame. */
const chunkLimit = 16 * 1024

function pieces(bytes: Uint8Array<ArrayBuffer>): Uint8Array<ArrayBuffer>[] {
    const out = []
    for (let from = 0; from < bytes.length; ) {
        let to = Math.min(from + chunkLimit, bytes.length)
        // Not inside a character: the bytes that continue one in UTF-8 begin with the bits 10.
        while (to < bytes.length && (bytes[to] & 0xc0) === 0x80) to--
        out.push(bytes.subarray(from, to))
        from = to
    }
    return out
}

const within = (value: number, most: number) => Math.min(Math.max(Math.floor(value), 1), most)

export function useTerminal(ticket: (signal: AbortSignal) => Promise<Ticket>, result: (result: unknown) => void) {
    const state = ref<TerminalState>('none')
    const why = ref('')
    const notice = ref('')
    /** Why the last image pasted into the terminal was not taken. */
    const refused = ref('')
    /** The name of the conversation of the latest ticket, "" for none. */
    const talk = ref('')
    /** The view of the conversation of the latest ticket, unknown until Reel says. */
    const short = ref<boolean>()
    /** A number for each conversation: the screen starts anew with it. */
    const session = ref(0)

    // What is held is the one conversation there is: a late answer or frame of another is dropped.
    let asking: AbortController | undefined
    let socket: WebSocket | undefined
    let size: { cols: number; rows: number } | undefined
    // Output that came before the screen was there to read it.
    let early: Uint8Array[] = []
    let screen: ((bytes: Uint8Array) => void) | undefined

    const busy = () => state.value === 'opening' || state.value === 'working'

    function drop() {
        asking?.abort()
        asking = undefined
        const old = socket
        socket = undefined
        old?.close()
    }

    function end(reason: string) {
        why.value = reason
        state.value = !reason ? 'ended' : state.value === 'working' ? 'broken-off' : 'failed'
        drop()
    }

    async function open() {
        if (busy()) return
        drop()
        early = []
        screen = undefined
        why.value = notice.value = refused.value = ''
        talk.value = ''
        short.value = undefined
        session.value++
        state.value = 'opening'
        const mine = (asking = new AbortController())
        let given: Ticket
        try {
            given = await ticket(mine.signal)
        } catch (error) {
            // A request that never got an answer says nothing a person can read.
            if (asking === mine) end(error instanceof TypeError ? 'Reel does not answer.' : (error as Error).message)
            return
        }
        if (asking !== mine) return
        asking = undefined
        talk.value = given.talk ?? ''
        if (given.error || !given.id) end(given.error || 'Reel gave no terminal.')
        else {
            // Before the socket, so that the screen knows the view ahead of the first byte.
            short.value = given.short
            connect(given.id)
        }
    }

    function connect(id: string) {
        const mine = new WebSocket('ws://' + location.host + '/terminals/' + encodeURIComponent(id))
        socket = mine
        mine.binaryType = 'arraybuffer'
        mine.onopen = () => socket === mine && report()
        mine.onmessage = ({ data }) => {
            if (socket !== mine) return
            if (typeof data === 'string') return frame(data)
            const bytes = new Uint8Array(data as ArrayBuffer)
            if (screen) screen(bytes)
            else early.push(bytes)
        }
        mine.onclose = () => {
            if (socket !== mine) return
            socket = undefined
            state.value = 'lost'
        }
    }

    function frame(data: string) {
        let told: { type?: unknown; text?: unknown; why?: unknown; result?: unknown }
        try {
            told = JSON.parse(data) ?? {}
        } catch {
            return
        }
        if (told.type === 'started') state.value = 'working'
        else if (told.type === 'notice') notice.value = String(told.text ?? '')
        else if (told.type === 'result') {
            notice.value = ''
            result(told.result)
        } else if (told.type === 'ended') end(String(told.why ?? ''))
        // The conversation goes on, without this page.
        else if (told.type === 'taken' || told.type === 'detached') {
            why.value = String(told.why ?? '')
            state.value = told.type
            drop()
        }
    }

    function report() {
        if (size && socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify(size))
    }

    /** What the person typed or pasted. */
    function send(input: string | Uint8Array<ArrayBuffer>) {
        if (socket?.readyState !== WebSocket.OPEN) return
        const bytes = typeof input === 'string' ? new TextEncoder().encode(input) : input
        for (const piece of pieces(bytes)) socket.send(piece)
    }

    /**
     * Gives the daemon an image the person pasted or dropped, and hands its path to typed, which
     * puts it into the terminal. A refusal is said, and nothing is typed.
     */
    async function paste(image: File, typed: (path: string) => void) {
        if (!talk.value || state.value !== 'working') return
        const mine = socket
        refused.value = ''
        if (!images.includes(image.type)) {
            refused.value = 'Only png, jpeg, gif and webp images can be pasted.'
            return
        }
        const token = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? ''
        try {
            const answer = await fetch('/terminal/' + encodeURIComponent(talk.value) + '/paste', {
                method: 'POST', credentials: 'same-origin', cache: 'no-store',
                headers: { Accept: 'application/json', 'X-CSRF-TOKEN': token, 'Content-Type': image.type },
                body: image,
            })
            if (!answer.ok) throw new Error(answer.status === 413 ? 'The image is larger than 10 MB.' : 'Reel answered ' + answer.status + '.')
            const { path, error } = (await answer.json()) as { path?: string; error?: string }
            // Of another conversation by now.
            if (socket !== mine) return
            if (error || !path) refused.value = error || 'Reel gave no path.'
            else typed(path)
        } catch (error) {
            if (socket === mine) refused.value = error instanceof TypeError ? 'Reel does not answer.' : (error as Error).message
        }
    }

    function resize(cols: number, rows: number) {
        if (!Number.isFinite(cols) || !Number.isFinite(rows)) return
        size = { cols: within(cols, 500), rows: within(rows, 300) }
        report()
    }

    /** Takes the output from here on, and what came before; returns how to stop. */
    function read(take: (bytes: Uint8Array) => void) {
        screen = take
        early.forEach(take)
        early = []
        return () => {
            if (screen === take) screen = undefined
        }
    }

    /** The person leaves it: nothing is left to say. then is called once the socket is closed. */
    function close(then?: () => void) {
        const old = socket
        drop()
        if (old && then) old.onclose = then
        early = []
        why.value = notice.value = refused.value = ''
        state.value = 'none'
    }

    /** The page is going: a browser may keep it for the way back, where it says the agent is gone. */
    function leave() {
        if (!busy()) return
        drop()
        state.value = 'lost'
    }

    return { state, why, notice, refused, session, talk, short, busy, open, close, leave, fail: end, send, paste, resize, read }
}
