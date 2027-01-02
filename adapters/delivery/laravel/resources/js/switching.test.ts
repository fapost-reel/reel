import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ReelItself from './components/ReelItself.vue'
import SwitchBar from './components/SwitchBar.vue'
import type { Reel } from './settings'
import type { Switching } from './switching'

enableAutoUnmount(afterEach)

const state: Switching = { managed: true, phase: '', target: '', current: '930049dbbbb', waitsFor: null, busy: false, problem: '', offer: null, previous: null, failed: null,
    versions: {}, news: [], unreleased: null, onMain: false, main: null, goBack: "sh '/data/before-main/go-back.sh'",
    back: "'/data/reel' back --data '/data'", oldParent: false }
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
const offer = { commit: 'c0ec2d5aaaa', at: '2026-12-25T15:40:00Z', missing: [] as string[], version: '0.2.0', news: [{ version: '0.2.0', text: '- Runs can be paused.' }] }
const main = { commit: 'abc1234ffff', at: '2026-12-26T10:00:00Z', missing: [] as string[], untested: true, unfit: '' }
const versions = { '930049dbbbb': '0.1.0', 'c0ec2d5aaaa': '0.2.0' }
const run = { kind: 'run' as const, project: 'p', name: 'app', task: 'payments-retry', run: 'r1', stage: 'implement', what: '', since: '2026-12-25T13:48:00Z' }

describe('This Mac with builds', () => {
    it('offers the newer release by its number and switches to it', async () => {
        const page = await itself({ offer, versions, news: [{ version: '0.1.0', text: '- The first.' }] })
        expect(said(page)).toContain('Stable, 0.1.0')
        expect(said(page)).toContain('What is new in 0.1.0')
        expect(page.findAll('li').map((li) => li.text())).toEqual(['The first.', 'Runs can be paused.'])
        const button = page.find('button')
        expect(button.text()).toBe('Switch to 0.2.0')
        await button.trigger('click')
        await flushPromises()
        expect(posted).toEqual([['/reel/switch', { commit: offer.commit, wait: false }]])
    })

    it('moves to main by a press of its own, which says what it costs to come back', async () => {
        const page = await itself({ main, versions, offer })
        expect(said(page)).toContain('the tests on this Mac were not run')
        expect(said(page)).toContain('goes back to the build before')
        expect(said(page)).toContain("'/data/reel' back --data '/data'")
        expect(said(page)).toContain('all that Reel wrote since is lost to it')
        expect(said(page)).not.toContain('reel login on')
        expect(said(page)).toContain("sh '/data/before-main/go-back.sh'")
        expect(said(page)).toContain('New release')
        const button = page.findAll('button').find((b) => b.text() === 'Move to main')
        await button!.trigger('click')
        await flushPromises()
        expect(posted).toEqual([['/reel/switch', { commit: main.commit, wait: false, main: true }]])
    })

    it('offers on main its next build and the way to releases, and no release', async () => {
        const page = await itself({ onMain: true, main, busy: true }, { inTheWay: [run] })
        expect(said(page)).toContain('Runs nowMain')
        expect(said(page)).not.toContain('New release')
        expect(page.findAll('button').map((b) => b.text())).toEqual(['Switch to abc1234 when the stage ends', 'Back to releases'])
        await page.findAll('button')[1]!.trigger('click')
        await flushPromises()
        expect(posted).toEqual([['/reel/releases', {}]])
    })

    it('says why a build of main was gone back from, and takes it only by a press', async () => {
        const page = await itself({ onMain: true, main: { ...main, unfit: 'it fell over after it had started, twice: panic: boom' } })
        expect(said(page)).toContain('Did not work')
        expect(said(page)).toContain('It fell over after it had started, twice: panic: boom. Reel does not take it by itself any more.')
        const button = page.findAll('button').find((b) => b.text() === 'Take it all the same')
        await button!.trigger('click')
        await flushPromises()
        expect(posted).toEqual([['/reel/switch', { commit: main.commit, wait: false, main: true }]])
    })

    it('says that Reel puts the records back with the build before where nothing was done since', async () => {
        const page = await itself({ onMain: true })
        expect(said(page)).toContain('Reel puts the records back with the build before if nothing was done since')
        expect(said(page)).toContain('otherwise it tries the same build again and again')
    })

    it('asks for a newer starter where the one there does not go back', async () => {
        const page = await itself({ onMain: true, oldParent: true })
        expect(said(page)).toContain('Run reel login on')
        expect(said(page)).toContain('may not go back by itself')
        expect(said(page)).not.toContain('Reel puts the records back')
        expect(said(page)).not.toContain('starts it once more')
    })

    it('has no button for a build of main that lacks a check', async () => {
        const lacking = await itself({ main: { ...main, missing: ['the tests on this Mac failed'] } })
        expect(lacking.find('button').exists()).toBe(false)
        expect(said(lacking)).toContain('the tests on this Mac failed')
    })

    it('says why a build of main did not start, and offers it once more', async () => {
        const failed = await itself({ main, failed: { commit: main.commit, why: 'it broke', at: main.at, fell: false } })
        expect(said(failed)).toContain('It broke.')
        expect(failed.find('button').text()).toBe('Try again')
    })

    it('shows a move under way in the row of main alone', async () => {
        const page = await itself({ main, offer, phase: 'trying', target: main.commit })
        expect(page.findAll('button').map((b) => b.text())).toEqual(['Trying it on a copy of your records'])
    })

    it('reads a wrapped line of the notes as one', async () => {
        const page = await itself({ offer: { ...offer, news: [{ version: '0.2.0', text: '- Runs can be paused\n  and stopped.\n- More.' }] } })
        expect(page.findAll('li').map((li) => li.text())).toEqual(['Runs can be paused and stopped.', 'More.'])
    })

    it('offers to wait while a run is in the way, and names it', async () => {
        const page = await itself({ offer, busy: true }, { inTheWay: [run] })
        expect(said(page)).toContain('Switch when the stage ends')
        expect(said(page)).toContain('Not now: payments-retry is at implement')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[1]).toEqual({ commit: offer.commit, wait: true })
    })

    it('promises no end of a stage while something else than a run is in the way', async () => {
        const page = await itself({ offer, busy: true }, { inTheWay: [run, { ...run, kind: 'dialog', run: '', what: '' }] })
        expect(said(page)).toContain('Switch when it ends')
    })

    it('names what a waiting switch waits for', async () => {
        const page = await itself({ offer, busy: true, phase: 'waiting', target: offer.commit }, { inTheWay: [run] })
        expect(said(page)).toContain('Waits: payments-retry is at implement')
        expect(said(page)).toContain('goes on with the next one by itself after the switch')
    })

    it('has no button for a release that lacks a check, says which and how to ask again', async () => {
        const page = await itself({ offer: { ...offer, missing: ['the tests on this Mac failed'] } })
        expect(page.find('button').exists()).toBe(false)
        expect(said(page)).toContain('the tests on this Mac failed')
        expect(said(page)).toContain('Run make stable again')
        expect(said(page)).not.toContain('make next')
    })

    it('says why the newest build of main is not offered', async () => {
        const page = await itself({ versions, unreleased: { commit: 'abc1234ffff', at: '2026-12-26T10:00:00Z' } })
        expect(said(page)).toContain('The newest build of main, abc1234, runs in next alone: it is not a release.')
        expect(page.find('button').exists()).toBe(false)
    })

    it('shows what a release says as text, never as markup', async () => {
        const text = '- <img src=x onerror="x()"> and **this**\n\n<b>bold</b>'
        const page = await itself({ offer: { ...offer, news: [{ version: '0.2.0', text }] } })
        expect(page.find('img').exists()).toBe(false)
        expect(page.findAll('li').map((li) => li.text())).toEqual(['<img src=x onerror="x()"> and **this**'])
        expect(said(page)).toContain('<b>bold</b>')
    })

    it('names a stable with no number as the build it is', async () => {
        const page = await itself({}, { build: { commit: '930049d', at: '2026-12-24T14:28:00Z', changed: false, version: '0.0.0+930049d' } })
        expect(said(page)).toContain('Stable, 0.0.0+930049d')
    })

    it('names the earlier build by its number, else by its commit', async () => {
        const previous = { commit: '930049dbbbb', why: '' }
        let page = await itself({ previous, versions })
        expect(page.find('button').text()).toBe('Go back to 0.1.0')
        page.unmount()
        page = await itself({ previous })
        expect(page.find('button').text()).toBe('Go back to 930049d')
    })

    it('says None with the command, and why there is no way back', async () => {
        const page = await itself({ previous: { commit: '930049dbbbb', why: 'Going back would lose work.' } })
        expect(said(page)).toContain('None')
        expect(said(page)).toContain('make stable')
        expect(said(page)).toContain('Going back would lose work.')
        expect(page.find('button').attributes('disabled')).toBeDefined()
    })

    it('shows the trial, and Try again for a build that did not start', async () => {
        let page = await itself({ offer, phase: 'trying', target: offer.commit })
        expect(said(page)).toContain('Trying it on a copy of your records')
        page.unmount()
        page = await itself({ offer, failed: { commit: offer.commit, why: 'it did not answer', at: '2026-12-25T16:02:00Z', fell: false } })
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

    it('names builds by their releases', async () => {
        answer = { ...state, versions, failed: { commit: offer.commit, why: 'it ended', at: '2026-12-25T16:02:00Z', fell: false } }
        let page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('0.2.0 did not start, so 0.1.0 goes on')
        page.unmount()
        answer = { ...state, versions, phase: 'stopping', target: offer.commit }
        page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('Reel is switching to 0.2.0.')
    })

    it('says that a build did not start until it is closed', async () => {
        answer = { ...state, failed: { commit: offer.commit, why: 'it ended', at: '2026-12-25T16:02:00Z', fell: false } }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('c0ec2d5 did not start, so 930049d goes on')
        await page.find('button').trigger('click')
        await flushPromises()
        expect(posted[0]?.[0]).toBe('/reel/dismiss')
    })

    it('says that Reel went back from a build that did not work, and that nothing is lost', async () => {
        answer = { ...state, failed: { commit: main.commit, why: 'it fell over, and the records are as they were before that build changed them', at: '2026-12-25T16:02:00Z', fell: true } }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('abc1234 did not work, so Reel went back to 930049d.')
        expect(said(page)).toContain('No work was lost.')
        expect(said(page)).not.toContain('did not start')
    })

    it('does not say "fell over" of a build that did not start and was gone back from', async () => {
        const why = 'it did not start, and it was started twice: it ended with exit status 1'
        answer = { ...state, failed: { commit: main.commit, why, at: '2026-12-25T16:02:00Z', fell: true } }
        const page = mount(SwitchBar, link)
        await flushPromises()
        expect(said(page)).toContain('abc1234 did not work, so Reel went back to 930049d.')
        expect(said(page)).toContain(why)
        expect(said(page)).not.toContain('fell over')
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
