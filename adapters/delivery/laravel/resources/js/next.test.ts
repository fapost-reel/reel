import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import LineMark from './components/LineMark.vue'
import ReelItself from './components/ReelItself.vue'
import TopBar from './components/TopBar.vue'
import type { Reel } from './settings'
import type { Frame } from './types'

vi.mock('./socket', () => ({ frameProps: [], reload: () => Promise.resolve(true), useLive: () => null }))
enableAutoUnmount(afterEach)
afterEach(() => document.querySelector('meta[name="reel-line"]')?.remove())

const link = { global: { stubs: { Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } } } }
function asNext(commit: string) {
    const meta = document.createElement('meta')
    meta.name = 'reel-line'
    meta.content = 'next'
    meta.dataset.commit = commit
    document.head.append(meta)
}
const frame = {
    projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off', suspended: '', reach: 'merge' },
    runs: [], decided: [], decidedCount: 0, now: '2026-12-25T14:00:00Z',
} as unknown as Frame
const header = () => mount(TopBar, { props: { frame, connection: 'live', list: false }, slots: { default: '<h1>This Mac</h1>' }, ...link })

describe('The mark of next', () => {
    it('stands beside the title in next, with its commit', () => {
        asNext('c0ec2d5')
        expect(header().find('.title').text()).toBe('This MacNext c0ec2d5')
    })

    it('has no commit for a build that carries none', () => {
        asNext('')
        expect(mount(LineMark).text()).toBe('Next')
    })

    it('is not there in stable', () => {
        expect(header().find('.title').text()).toBe('This Mac')
    })
})

const reel: Reel = { build: { commit: 'c0ec2d5', at: '2026-12-25T15:40:00Z', changed: false }, inTheWay: [], copy: null, unread: '', backups: '/b', stable: { runs: true, build: '930049d', address: 'http://reel.localhost:4747' } }
const said = (more: Partial<Reel>) =>
    mount(ReelItself, { props: { reel: { ...reel, ...more }, now: '2026-12-25T16:00:00Z', project: 'p', going: true }, ...link }).text().replace(/\s+/g, ' ')

describe('Reel itself in next', () => {
    it('says which next runs and where stable is', () => {
        const text = said({})
        expect(text).toContain('Next, c0ec2d5')
        expect(text).toContain('it has its own records and sends no messages.')
        expect(text).toContain('930049d, runs')
        expect(text).toContain('Your work goes on there, at http://reel.localhost:4747. A project that stable has cannot be added here.')
        expect(text).not.toContain('Safe to stop')
    })

    it('names next by its version and stable by its release, else by what it says', () => {
        const build = { commit: 'c0ec2d5', at: '2026-12-25T15:40:00Z', changed: false, version: '0.1.0+c0ec2d5' }
        const stable = { runs: true, build: '930049d', version: '0.1.0+930049d', release: '0.1.0', address: 'a' }
        expect(said({ build, stable })).toContain('Next, 0.1.0+c0ec2d5')
        expect(said({ build, stable })).toContain('0.1.0, runs')
        expect(said({ stable: { ...stable, release: '' } })).toContain('0.1.0+930049d, runs')
        expect(said({ stable: { runs: true, build: '930049d', address: 'a' } })).toContain('930049d, runs')
    })

    it('says that stable does not answer and what that holds up', () => {
        const text = said({ stable: { runs: false, build: '', address: '' } })
        expect(text).toContain('Does not answer')
        expect(text).toContain('Start it with reel serve')
        expect(text).toContain('no project can be added here and the autopilot takes no task.')
    })
})
