import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ReelItself from './components/ReelItself.vue'
import type { Login, Reel } from './settings'

const daemon = vi.hoisted(() => ({ told: [] as [string, unknown][], asked: [] as string[][], message: '', down: false }))
vi.mock('./socket', () => ({ frameProps: [], reload: (only: string[]) => Promise.resolve(daemon.asked.push(only) > 0), useLive: () => null }))
vi.mock('./actions', async (actual) => ({
    ...(await actual<typeof import('./actions')>()),
    tell: (path: string, _: AbortSignal, body: unknown) => {
        daemon.told.push([path, body])
        return daemon.down ? Promise.reject(new Error('gone')) : Promise.resolve({ message: daemon.message })
    },
}))
enableAutoUnmount(afterEach)
afterEach(() => Object.assign(daemon, { told: [], asked: [], message: '', down: false }))

const off: Login = { unknown: '', on: false, broken: false, mine: false, builds: true, folder: '', loaded: 'no', pending: false, missing: null, leftOut: null, gaveUp: false, failure: null, log: '/l/reel.log', commit: '' }
const on: Login = { ...off, on: true, loaded: 'yes', commit: 'c0ec2d5' }
const reel: Reel = { build: null, inTheWay: [], copy: null, unread: '', backups: '/b', stable: null }
const page = (login?: Login, more: Partial<Reel> = {}) =>
    mount(ReelItself, { props: { reel: { ...reel, ...more }, login, now: '2026-12-26T12:00:00Z', project: 'p', going: true }, global: { stubs: { Link: true } } })
function row(login: Login) {
    const found = page(login).findAll('tr').find((r) => r.find('th').text() === 'Start at login')!
    return { text: found.text().replace(/\s+/g, ' '), buttons: found.findAll('button'), found }
}

describe('Start at login', () => {
    it.each<[string, Login, string[], string | null]>([
        ['off', off, ['Off.', 'Reel starts when you log in to this Mac and comes back after a crash.', 'reel serve opens its page.', '~/Library/LaunchAgents', '~/Library/Application Support/Reel Login', 'new background item', 'removes both'], 'Turn on'],
        ['off while this Reel is the login’s', { ...off, mine: true }, ['Off.', 'This Reel goes on until it stops or you log out, and does not come back.'], 'Turn on'],
        ['on, the login’s', { ...on, mine: true }, ['On.', 'It comes back after a crash.'], 'Turn off'],
        ['on, pending', { ...on, mine: true, pending: true }, ['What was changed since it started holds from your next login.'], 'Turn off'],
        ['on, started by hand', on, ['On.', 'From your next login; this one was started by hand and does not come back after a crash.'], 'Turn off'],
        ['on, not loaded', { ...on, loaded: 'no' }, ['macOS does not start it. Allow it in System Settings, General, Login Items & Extensions, then turn it off and on.'], 'Turn off'],
        ['on for another folder', { ...on, folder: '/other/data' }, ['On for /other/data'], 'Turn off'],
        ['broken', { ...on, broken: true }, ['Turn it off and on.'], 'Turn off'],
        ['no builds', { ...off, builds: false }, ['Off.', 'Only a Reel with builds can: run make stable in Reel’s own repository.'], null],
        ['cannot be told', { ...off, unknown: 'The folder cannot be read.' }, ['Not known', 'The folder cannot be read.'], null],
    ])('says how it stands: %s', (_, login, said, button) => {
        const got = row(login)
        for (const words of said) expect(got.text).toContain(words)
        expect(got.buttons.map((b) => b.text())).toEqual(button ? [button] : [])
        // It is not the one main button of the screen.
        expect(got.buttons.some((b) => b.classes('primary'))).toBe(false)
    })

    it('does not say On where it is off or cannot be told', () => {
        for (const login of [off, { ...off, builds: false }, { ...on, unknown: 'No.' }]) expect(row(login).found.find('.set-value').text()).not.toContain('On.')
    })

    it('shows the commit, the missing tools, what was left out and the last failure', () => {
        const got = row({ ...on, missing: ['gh', 'glab'], leftOut: ['HTTP_PROXY'], gaveUp: true, failure: { why: 'the port 4747 is taken', at: '2026-12-26T09:00:00Z' } })
        expect(got.text).toContain('c0ec2d5')
        expect(got.text).toContain('Not found by a Reel started at login: gh, glab. Run reel login on in a terminal that finds them.')
        expect(got.text).toContain('Left out, since it may hold a password: HTTP_PROXY.')
        expect(got.text).toContain('the port 4747 is taken')
        expect(got.text).toContain('/l/reel.log')
        expect(got.text).toContain('gave up')
    })

    it('does not say again what the list of programs says of this Reel', () => {
        const said = (missing: string[], here: string[]) =>
            mount(ReelItself, { props: { reel, login: { ...on, missing }, here, now: '2026-12-26T12:00:00Z', project: 'p', going: true }, global: { stubs: { Link: true } } })
                .text()
                .replace(/\s+/g, ' ')
        expect(said(['gh', 'glab'], ['glab'])).toContain('Not found by a Reel started at login: gh. Run reel login on')
        expect(said(['gh', 'glab'], ['gh', 'glab'])).not.toContain('Not found by a Reel started at login')
    })

    it('is there with builds too, and not in next or where none is given', () => {
        document.head.innerHTML = ''
        expect(page(undefined).text()).not.toContain('Start at login')
        expect(page(off, { stable: { runs: true, build: '', address: 'a' } }).text()).not.toContain('Start at login')
    })

    it('presses, asks for the row again and shows a refusal', async () => {
        daemon.message = 'Launchctl bootstrap: exit status 5.'
        const got = row(off)
        await got.buttons[0].trigger('click')
        await flushPromises()
        expect(daemon.told).toEqual([['/reel/login', { on: true }]])
        expect(daemon.asked).toEqual([['login']])
        expect(got.found.text()).toContain('Launchctl bootstrap: exit status 5.')
        daemon.down = true
        const again = row(on)
        await again.buttons[0].trigger('click')
        await flushPromises()
        expect(daemon.told[1]).toEqual(['/reel/login', { on: false }])
        expect(again.found.text()).toContain('Reel does not answer')
    })
})
