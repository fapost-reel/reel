import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Handlers } from './live'
import { choose, projectSource, reload } from './socket'

const fake = vi.hoisted(() => {
    const state = {
        connection: 'connected',
        listeners: 0,
        clients: 1,
        subscriptions: [] as { name: string; client: number }[],
        left: [] as string[],
        reload: vi.fn(),
        /** Who listens for an answer that sends the page elsewhere. */
        located: [] as ((event: { detail: { versionChange: boolean } }) => void)[],
    }
    const channel = { listen: () => channel, subscribed: () => channel, error: () => channel }
    const connector = {
        onConnectionChange() {
            state.listeners++
            return () => state.listeners--
        },
        connect: () => state.clients++,
        disconnect: () => {},
        pusher: {
            get connection() {
                return { state: state.connection }
            },
        },
    }
    const echo = {
        connector,
        private(name: string) {
            state.subscriptions.push({ name, client: state.clients })
            return channel
        },
        leave: (name: string) => state.left.push(name),
    }
    return { state, echo }
})

vi.mock('@laravel/echo-vue', () => ({ configureEcho: () => {}, echo: () => fake.echo }))
vi.mock('@inertiajs/vue3', () => ({
    router: {
        reload: fake.state.reload,
        on(_event: 'location', listener: (typeof fake.state.located)[number]) {
            fake.state.located.push(listener)
            return () => (fake.state.located = fake.state.located.filter((l) => l !== listener))
        },
    },
}))

const handlers: Handlers = { message() {}, subscribed() {}, status() {} }

beforeEach(() => {
    Object.assign(fake.state, { connection: 'connected', listeners: 0, clients: 1, subscriptions: [], left: [], located: [] })
})

describe('reconnecting', () => {
    it('makes a new client, subscribed anew with one set of listeners', () => {
        const source = projectSource('p1')
        const stop = source.listen(handlers)
        fake.state.connection = 'unavailable'
        source.reconnect()
        expect(fake.state.left).toEqual(['projects.p1'])
        expect(fake.state.clients).toBe(2)
        expect(fake.state.subscriptions).toEqual([
            { name: 'projects.p1', client: 1 },
            { name: 'projects.p1', client: 2 },
        ])
        expect(fake.state.listeners).toBe(1)
        stop()
        expect(fake.state.listeners).toBe(0)
    })

    it('leaves a connected client alone', () => {
        const source = projectSource('p1')
        source.listen(handlers)
        source.reconnect()
        expect(fake.state.clients).toBe(1)
        expect(fake.state.left).toEqual([])
        expect(fake.state.subscriptions).toHaveLength(1)
    })
})

describe('asking again', () => {
    // A project's address leads to its newest run. Once a run is on the page, the browser has to
    // be at that run's own address, or the next request would follow a newer one.
    it('takes the address the answer came from, in place of the one before', () => {
        void reload(['run'], { 'X-Reel-After': '7' })
        const options = fake.state.reload.mock.lastCall![0]
        expect(options).toMatchObject({ only: ['run'], headers: { 'X-Reel-After': '7' }, replace: true })
        expect(options.preserveUrl).toBeFalsy()
    })
})

// Another build of Reel answers with another version of the page, and the library leaves a request
// in the background without an answer: the page would ask for ever.
describe('an answer from another build', () => {
    it('loads the page anew, and an answer that leads elsewhere does not', async () => {
        const restart = vi.fn()
        vi.stubGlobal('location', { reload: restart })
        for (const versionChange of [false, true]) {
            const answered = reload(['run'])
            for (const listener of fake.state.located) listener({ detail: { versionChange } })
            fake.state.reload.mock.lastCall![0].onFinish()
            expect(await answered).toBe(false)
            expect(restart).toHaveBeenCalledTimes(versionChange ? 1 : 0)
            expect(fake.state.located).toEqual([])
        }
        vi.unstubAllGlobals()
    })
})

// The build changes without the person asking for it, so what they are typing is not theirs to lose.
describe('an answer from another build while a person types', () => {
    it('loads the page anew only once what was typed is gone', async () => {
        const restart = vi.fn()
        vi.stubGlobal('location', { reload: restart })
        const field = document.createElement('textarea')
        document.body.append(field)
        field.value = 'half a remark'
        field.dispatchEvent(new Event('input', { bubbles: true }))
        const ask = () => {
            void reload(['run'])
            for (const listener of fake.state.located) listener({ detail: { versionChange: true } })
            fake.state.reload.mock.lastCall![0].onFinish()
        }
        ask()
        projectSource('p1').restart()
        expect(restart).not.toHaveBeenCalled()
        field.value = ''
        ask()
        expect(restart).toHaveBeenCalledTimes(1)
        field.remove()
        vi.unstubAllGlobals()
    })
})

// The person's click changes the address. An answer asked for under the old one would put the
// page back to what it showed then.
describe('a choice made while the page asks again', () => {
    it('cancels the request and asks anew once the choice has arrived', async () => {
        fake.state.reload.mockClear()
        let answered: boolean | undefined
        void reload(['run', 'node']).then((ok) => (answered = ok))
        const first = fake.state.reload.mock.lastCall![0]
        const cancel = vi.fn(() => first.onFinish())
        first.onCancelToken({ cancel })
        let arrived!: () => void
        choose((done) => (arrived = done))
        expect(cancel).toHaveBeenCalled()
        await Promise.resolve()
        expect(fake.state.reload).toHaveBeenCalledTimes(1)
        expect(answered).toBeUndefined()

        arrived()
        await vi.waitFor(() => expect(fake.state.reload).toHaveBeenCalledTimes(2))
        const second = fake.state.reload.mock.lastCall![0]
        expect(second.only).toEqual(['run', 'node'])
        second.onSuccess()
        second.onFinish()
        await vi.waitFor(() => expect(answered).toBe(true))
    })
})

// The re-read on focus runs beside the live reload; a choice must drop both.
describe('a choice made with two requests in flight', () => {
    it('cancels each of them and asks both anew', async () => {
        fake.state.reload.mockClear()
        void reload(['run'])
        void reload(['queue'])
        const cancels = fake.state.reload.mock.calls.map(([options]) => {
            const cancel = vi.fn(() => options.onFinish())
            options.onCancelToken({ cancel })
            return cancel
        })
        let arrived!: () => void
        choose((done) => (arrived = done))
        for (const cancel of cancels) expect(cancel).toHaveBeenCalledTimes(1)

        arrived()
        await vi.waitFor(() => expect(fake.state.reload).toHaveBeenCalledTimes(4))
        for (const [options] of fake.state.reload.mock.calls.slice(2)) {
            options.onSuccess()
            options.onFinish()
        }
    })
})
