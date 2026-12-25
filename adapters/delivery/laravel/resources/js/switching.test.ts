import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ReelItself from './components/ReelItself.vue'
import SwitchBar from './components/SwitchBar.vue'
import type { Reel } from './settings'
import type { Switching } from './switching'

enableAutoUnmount(afterEach)

const state: Switching = { managed: true, phase: '', target: '', current: '930049dbbbb', waitsFor: null, busy: false, problem: '', offer: null, previous: null, failed: null }
let answer: Switching
const posted: [string, unknown][] = []

beforeEach(() => {
    posted.length = 0
    document.head.innerHTML = '<meta name="reel-builds" content="1">'
    vi.stubGlobal('fetch', async (path: string, options: RequestInit = {}) => {
        if (options.method === 'POST') posted.push([path, JSON.parse(String(options.body))])
        return { ok: true, status: 200, json: async () => (options.method === 'POST' ? { message: '' } : answer) }
    })
})
afterEach(() => vi.unstubAllGlobals())

const reel: Reel = { build: { commit: '930049d', at: '2026-12-24T14:28:00Z', changed: false }, inTheWay: [], copy: null, unread: '', backups: '' }
const link = { global: { stubs: { Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } } } }

async function itself(more: Partial<Switching>, under: Partial<Reel> = {}) {
    answer = { ...state, ...more }
    const page = mount(ReelItself, { props: { reel: { ...reel, ...under }, now: '2026-12-25T14:00:00Z', project: 'p', going: true }, ...link })
    await flushPromises()
    return page
}
const said = (page: { text: () => string }) => page.text().replace(/\s+/g, ' ')
const offer = { commit: 'c0ec2d5aaaa', at: '2026-12-25T15:40:00Z', missing: [] as string[] }
const run = { kind: 'run' as const, project: 'p', name: 'app', task: 'payments-retry', run: 'r1', stage: 'implement', what: '', since: '2026-12-25T13:48:00Z' }

describe('This Mac with builds', () => {
    it('offers the newer build and switches to it', async () => {
        const page = await itself({ offer })
        expect(said(page)).toContain('Stable, 930049d')
        const button = page.find('button')
        expect(button.text()).toBe('Switch to c0ec2d5')
        await button.trigger('click')
        await flushPromises()
        expect(posted).toEqual([['/reel/switch', { commit: offer.commit, wait: false }]])
    })

    it('offers to wait while a run is in the way, and names it', async () => {
        const page = await itself({ offer, busy: true }, { inTheWay: [run] })
        expect(said(page)).toContain('Switch when it ends')
        expect(said(page)).toContain('Not now: payments-retry is at implement')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[1]).toEqual({ commit: offer.commit, wait: true })
    })

    it('names what a waiting switch waits for', async () => {
        const page = await itself({ offer, busy: true, phase: 'waiting', target: offer.commit }, { inTheWay: [run] })
        expect(said(page)).toContain('Waits: payments-retry is at implement')
    })

    it('has no button for a build that lacks a check, and says which', async () => {
        const page = await itself({ offer: { ...offer, missing: ['the tests on this Mac failed'] } })
        expect(page.find('button').exists()).toBe(false)
        expect(said(page)).toContain('the tests on this Mac failed')
    })

    it('says None with the command, and why there is no way back', async () => {
        const page = await itself({ previous: { commit: '930049dbbbb', why: 'Going back would lose work.' } })
        expect(said(page)).toContain('None')
        expect(said(page)).toContain('make next')
        expect(said(page)).toContain('Going back would lose work.')
        expect(page.find('button').attributes('disabled')).toBeDefined()
    })

    it('shows the trial, and Try again for a build that did not start', async () => {
        let page = await itself({ offer, phase: 'trying', target: offer.commit })
        expect(said(page)).toContain('Trying it on a copy of your records')
        page.unmount()
        page = await itself({ offer, failed: { commit: offer.commit, why: 'it did not answer', at: '2026-12-25T16:02:00Z' } })
        expect(said(page)).toContain('Did not start')
        expect(page.find('button').text()).toBe('Try again')
    })
})

describe('The bar over every page', () => {
    it('lets a waiting switch be given up', async () => {
        answer = { ...state, phase: 'waiting', target: offer.commit, waitsFor: [{ project: 'p', run: 'r1', task: 'payments-retry' }] }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('when payments-retry ends or waits for you')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[0]).toBe('/reel/cancel')
    })

    it('says that a build did not start until it is closed', async () => {
        answer = { ...state, failed: { commit: offer.commit, why: 'it ended', at: '2026-12-25T16:02:00Z' } }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('c0ec2d5 did not start, so 930049d goes on')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[0]).toBe('/reel/dismiss')
    })

    it('says why a press came to nothing until it is closed', async () => {
        answer = { ...state, problem: 'Nothing was switched: under way are run of a.' }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('Nothing was switched')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[0]).toBe('/reel/dismiss')
    })

    it('asks nothing of a Reel that has no builds', async () => {
        document.head.innerHTML = ''
        const asked = vi.fn()
        vi.stubGlobal('fetch', asked)
        mount(SwitchBar, link)
        await flushPromises()
        expect(asked).not.toHaveBeenCalled()
    })
})
