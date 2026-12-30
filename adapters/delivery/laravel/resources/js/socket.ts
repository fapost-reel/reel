// The browser's side of live.ts: Echo on the daemon's own address.
import { router } from '@inertiajs/vue3'
import { configureEcho, echo } from '@laravel/echo-vue'
import { onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import { follow, type Part, type Source, type State } from './live'
import { loadAnew } from './typed'

export function configureSocket() {
    configureEcho({
        broadcaster: 'reverb',
        key: 'reel',
        wsHost: location.hostname,
        wsPort: Number(location.port || 80),
        forceTLS: false,
        // Only the socket of this address: the library's fallbacks load from the internet.
        enabledTransports: ['ws'],
        disableStats: true,
        namespace: false,
    })
}

/** The part of Echo's Pusher connector that is used here. */
interface Connector {
    onConnectionChange(callback: (status: string) => void): () => void
    connect(): void
    disconnect(): void
    pusher: { connection: { state: string } }
}

/** The messages of a project, or with "" those of every project, also of one added later. */
export function projectSource(project: string): Source {
    const name = project ? 'projects.' + project : 'projects'
    const connector = () => echo().connector as unknown as Connector
    let close = () => {}
    let open = () => {}

    return {
        listen(handlers) {
            open = () => {
                const off = connector().onConnectionChange((status) => handlers.status(status))
                echo()
                    .private(name)
                    .listen('journal', handlers.message)
                    .subscribed(() => handlers.subscribed())
                    .error(() => handlers.status('refused'))
                close = () => {
                    off()
                    echo().leave(name)
                }
            }
            open()
            return () => close()
        },
        async probe() {
            const answer = await fetch(location.href, { credentials: 'same-origin', cache: 'no-store' })
            return answer.status
        },
        // After a few failures the library takes the WebSocket for unusable and stops trying, so
        // a new client of it is made.
        reconnect() {
            if (connector().pusher.connection.state === 'connected') return
            close()
            connector().disconnect()
            connector().connect()
            open()
        },
        restart: loadAnew,
    }
}

/** Cancels each request that is on its way, and the person's choice still on its way. */
const cancels = new Set<() => void>()
let moving: Promise<void> | undefined

/**
 * Makes a visit of the person's own that changes what the page shows. An answer asked for before
 * it would put the old back, so that request is dropped and made again once the visit is over.
 */
export function choose(visit: (done: () => void) => void) {
    const arrived = new Promise<void>((done) => visit(done)).then(() => {
        if (moving === arrived) moving = undefined
    })
    moving = arrived
    // A copy: a cancelled request takes itself out of the set.
    for (const cancel of [...cancels]) cancel()
}

/** Asks the server for some props again; false when no answer came. */
export async function reload(only: string[], headers: Record<string, string> = {}): Promise<boolean> {
    for (;;) {
        while (moving) await moving
        const answered = await request(only, headers)
        if (answered !== 'dropped') return answered
    }
}

function request(only: string[], headers: Record<string, string>) {
    return new Promise<boolean | 'dropped'>((resolve) => {
        let answered = false
        let dropped = false
        let cancel: (() => void) | undefined
        // Another build of Reel answers: this page is of the one before, and the library loads it anew
        // only for a visit of the person's own.
        const located = router.on('location', (event) => {
            if (event.detail.versionChange) loadAnew()
        })
        const failed = () => {
            resolve(false)
            // The page says itself what is wrong; no overlay.
            return false
        }
        router.reload({
            only,
            headers,
            // The address is taken from the answer: a project's address leads to a run's own,
            // and the next request has to go there.
            replace: true,
            onCancelToken: (token) => {
                cancel = () => {
                    dropped = true
                    token.cancel()
                }
                cancels.add(cancel)
            },
            onSuccess: () => (answered = true),
            onError: () => (answered = true),
            onHttpException: failed,
            onNetworkError: failed,
            onFinish: () => {
                located()
                if (cancel) cancels.delete(cancel)
                resolve(dropped ? 'dropped' : answered)
            },
        })
    })
}

export const frameProps = ['projects', 'autopilot', 'runs', 'waitingCount', 'notice', 'now']

interface Followed {
    /** "" for every project. */
    project: string
    run(): string
    pause?: number
    /** The props and headers that bring the page up to date. */
    request(part: Part): { only: string[]; headers?: Record<string, string> }
}

/** Follows a project for as long as the component is shown. */
export function useLive({ project, run, pause, request }: Followed): Ref<State> {
    const state = ref<State>('connecting')
    let stop = () => {}
    onMounted(() => {
        stop = follow(projectSource(project), {
            run,
            pause,
            reload(part) {
                const { only, headers } = request(part)
                return reload(only, headers)
            },
            state: (next) => (state.value = next),
        })
    })
    onBeforeUnmount(() => stop())
    return state
}
