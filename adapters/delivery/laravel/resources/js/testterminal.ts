// A socket and a daemon for the tests of the terminal and of the dialog.
import { flushPromises } from '@vue/test-utils'
import { vi } from 'vitest'

export class Socket {
    static OPEN = 1
    static all: Socket[] = []
    readyState = 0
    binaryType = ''
    closed = false
    sent: (string | Uint8Array)[] = []
    onopen?: () => void
    onmessage?: (event: { data: unknown }) => void
    onclose?: () => void
    constructor(public url: string) {
        Socket.all.push(this)
    }
    send(data: string | Uint8Array) {
        this.sent.push(typeof data === 'string' ? data : data.slice())
    }
    close() {
        this.closed = true
        this.readyState = 3
    }
    // What the daemon does.
    accept() {
        this.readyState = 1
        this.onopen?.()
    }
    tell(frame: object) {
        this.onmessage?.({ data: JSON.stringify(frame) })
    }
    write(text: string) {
        this.onmessage?.({ data: new TextEncoder().encode(text).buffer })
    }
    drop() {
        this.readyState = 3
        this.onclose?.()
    }
    /** What was typed, as the daemon reads it. */
    get typed() {
        return this.sent.filter((data) => typeof data !== 'string')
    }
}

export const socket = () => Socket.all.at(-1)!

export interface Asked {
    path: string
    init: RequestInit
}

/** Stands in for the daemon: the sockets, and a ticket for each request. */
export function daemon(answer: () => Promise<{ id: string; error: string; talk?: string; short?: boolean }> = async () => ({ id: 't1', error: '' })) {
    Socket.all = []
    const asked: Asked[] = []
    vi.stubGlobal('WebSocket', Socket)
    vi.stubGlobal('fetch', async (path: string, init: RequestInit) => {
        asked.push({ path, init })
        const body = await answer()
        return { ok: true, status: 200, json: async () => body }
    })
    return asked
}

/** Until the terminal's library, loaded on demand, has drawn itself. */
export async function until(ready: () => boolean) {
    await vi.waitFor(() => {
        if (!ready()) throw new Error('not yet')
    })
    await flushPromises()
}
