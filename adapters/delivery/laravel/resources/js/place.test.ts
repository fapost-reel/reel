import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, describe, expect, it, vi } from 'vitest'
import CheckPlace from './components/CheckPlace.vue'
import type { Place, PlaceContainer } from './place'

vi.mock('@inertiajs/vue3', () => ({ router: { post: vi.fn() } }))
enableAutoUnmount(afterEach)
afterEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(router.post).mockReset()
})

const container = (over: Partial<PlaceContainer> = {}): PlaceContainer => ({
    name: 'box-php-1', user: 'devilbox', folder: '/shared/httpd/shop', running: true, socket: false, start: 'docker compose up -d in ~/stack',
    digest: 'd1', mounts: [{ source: '~/.ssh', target: '/home/devilbox/.ssh', write: false, new: false }], ...over,
})
const place = (over: Partial<Place> = {}): Place => ({
    choice: '', found: 'container', signs: '', error: '', container: container(), shared: '~/sites', trees: '~/sites/shop.worktrees/reel-runs',
    allowedAt: null, changed: false, known: false, closed: '', tampered: [], ...over,
})

async function shown(answer: Place | Error) {
    vi.stubGlobal('fetch', vi.fn(() => (answer instanceof Error ? Promise.reject(answer) : Promise.resolve({ ok: true, json: () => Promise.resolve(answer) }))))
    const view = mount(CheckPlace, { props: { address: '/projects/p' } })
    await flushPromises()
    return view
}
const buttons = (view: ReturnType<typeof mount>) => view.findAll('button').map((b) => b.text())

describe('where the checks run', () => {
    it('says that it looks, and that it could not', async () => {
        vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})))
        expect(mount(CheckPlace, { props: { address: '/projects/p' } }).text()).toContain('Looking for a container')
        expect((await shown(new Error('no'))).find('[role="alert"]').text()).toContain('could not be read')
    })

    it('keeps a project with no container on this Mac, with nothing to press', async () => {
        const view = await shown(place({ found: 'none', container: null }))
        expect(view.text()).toContain('On this Mac. No container was found.')
        expect(buttons(view)).toEqual([])
    })

    it('sends no project of a Devilbox that is gone to this Mac by itself', async () => {
        const view = await shown(place({ found: 'none', container: null, known: true }))
        expect(view.text()).toContain('Devilbox shared this folder before')
        expect(buttons(view)).toEqual(['Run them on this Mac'])
    })

    it('tells the risks of a found container and allows exactly what was shown', async () => {
        const view = await shown(place())
        for (const said of ['Not chosen.', 'box-php-1', 'read your SSH keys in ~/.ssh', 'every project in ~/sites', 'reach programs that listen on this Mac', 'leave a process behind']) {
            expect(view.text()).toContain(said)
        }
        expect(buttons(view)).toEqual(['Allow the checks in this container', 'Run them on this Mac'])
        await view.findAll('button')[0].trigger('click')
        expect(vi.mocked(router.post).mock.calls[0].slice(0, 2)).toEqual(['/projects/p/settings/place/allow', { digest: 'd1' }])
    })

    it('offers no container where this Reel runs no checks in one', async () => {
        for (const choice of ['', 'container'] as const) {
            const view = await shown(place({ choice, closed: 'this Reel stands beside another', allowedAt: '2026-12-25T10:00:00Z' }))
            expect(view.text()).toContain('No checks run yet. Choose this Mac: this Reel stands beside another.')
            expect(view.text()).not.toContain('In the container')
            expect(buttons(view)).toEqual(choice ? ['Turn off', 'Run them on this Mac'] : ['Run them on this Mac'])
        }
    })

    it('shows what was allowed and where the trees go', async () => {
        const view = await shown(place({ choice: 'container', allowedAt: '2026-12-25T16:40:00Z' }))
        expect(view.text()).toContain('In the container. Allowed on')
        expect(view.text()).toContain('~/sites/shop.worktrees/reel-runs, removed when a run is done')
        expect(buttons(view)).toEqual(['Turn off', 'Run them on this Mac'])
    })

    it('marks the new folder of a changed container and asks again', async () => {
        const mounts = [{ source: '~/docs', target: '/docs', write: true, new: true }]
        const view = await shown(place({ choice: 'container', changed: true, container: container({ mounts }) }))
        expect(view.text()).toContain('The container has changed since you allowed it.')
        expect(view.find('li.new').text()).toContain('read, write · new')
        expect(view.find('details').attributes('open')).toBeDefined()
        expect(buttons(view)).toEqual(['Allow the checks in this container', 'Turn off', 'Run them on this Mac'])
    })

    it('offers no yes to a container that is stopped or holds the socket', async () => {
        const stopped = await shown(place({ container: container({ running: false }) }))
        expect(stopped.text()).toContain('docker compose up -d in ~/stack')
        expect(buttons(stopped)).toEqual(['Run them on this Mac'])
        const socket = await shown(place({ container: container({ socket: true }) }))
        expect(socket.text()).toContain("holds Docker's socket")
        expect(buttons(socket)).toEqual(['Run them on this Mac'])
    })

    it('says of another kind of container that Reel cannot run checks there yet', async () => {
        const view = await shown(place({ found: 'other', signs: 'a DDEV project (.ddev/)', container: null }))
        expect(view.text()).toContain('a container that Reel cannot run checks in yet: a DDEV project (.ddev/)')
        expect(buttons(view)).toEqual(['Run them on this Mac'])
    })

    it('names the changed files and takes the look', async () => {
        const view = await shown(place({ tampered: ['.git/config', '<tree>/.reel'], found: 'none', container: null }))
        expect(view.findAll('.place-files li').map((li) => li.text())).toEqual(['.git/config', '<tree>/.reel'])
        await view.findAll('button').find((b) => b.text() === 'I have looked')!.trigger('click')
        expect(vi.mocked(router.post).mock.calls[0][0]).toBe('/projects/p/settings/place/looked')
    })
})
