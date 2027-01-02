import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import ReelItself from './components/ReelItself.vue'
import Machine from './pages/Machine.vue'
import type { Bot, Messages, Reel, UnderWay } from './settings'

const live = vi.hoisted(() => ({ only: [] as string[], asked: [] as string[][] }))
vi.mock('./socket', () => ({
    frameProps: ['notice'],
    reload: (only: string[]) => Promise.resolve(live.asked.push(only) > 0),
    useLive: ({ request }: { request: (part: object) => { only: string[] } }) => {
        live.only = request({}).only
        return ref('live')
    },
}))
enableAutoUnmount(afterEach)

const none: Reel = { build: null, inTheWay: [], copy: null, unread: '', backups: '/data/backups' }
const under = (more: Partial<UnderWay>): UnderWay => ({ kind: 'run', project: 'p', name: 'app', task: 'payments-retry', run: 'r1', stage: 'implement', what: '', since: '2026-12-25T13:48:00Z', ...more })
const itself = (reel: Partial<Reel>) =>
    mount(ReelItself, {
        props: { reel: { ...none, ...reel }, now: '2026-12-25T14:00:00Z', project: 'p', going: true },
        global: { stubs: { Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } } },
    })
const text = (reel: Partial<Reel>) => itself(reel).text().replace(/\s+/g, ' ')

const notices: Messages = { reason: '', mac: true, autopilot: true, manual: false, chat: { id: '42', name: 'Ada' }, telegram: null, desktop: null }
const bot: Bot = { state: 'saved', saved: '2026-12-25T09:00:00Z', reason: '' }

describe('This Mac under a live refresh', () => {
    it('asks for the messages again and shows what came', async () => {
        const page = mount(Machine, {
            props: {
                projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
                runs: [], now: '2026-12-25T14:00:00Z', notices, bot, reel: none,
                machine: { parallel: 1, spoken: '', documents: '', languages: [{ code: 'en', name: 'English', own: 'English' }, { code: 'ru', name: 'Russian', own: 'Русский' }], token: { state: 'saved' as const, saved: bot.saved, until: bot.saved, reason: '', commands: [] }, address: '', data: '' },
            },
            global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } },
        })
        expect(live.only).toContain('notices')
        expect(live.only).not.toContain('bot')
        expect(live.only).not.toContain('machine')
        expect(page.text()).not.toContain('Last message')
        await page.setProps({ notices: { ...notices, telegram: { state: 'failed', reason: 'no connection to Telegram', where: 'shop · fix-login', at: '2026-12-25T14:02:00Z' } } })
        expect(page.text()).toContain('Did not go out')
    })
})

describe('This Mac', () => {
    it('lists the programs Reel uses, and says of a missing one there and not at Start at login too', () => {
        const page = mount(Machine, {
            props: {
                projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
                runs: [], now: '2026-12-25T14:00:00Z', reel: none,
                machine: { parallel: 1, spoken: '', documents: '', languages: [{ code: 'en', name: 'English', own: 'English' }, { code: 'ru', name: 'Russian', own: 'Русский' }], token: { state: 'saved' as const, saved: bot.saved, until: bot.saved, reason: '', commands: [] }, address: '', data: '' },
                login: { unknown: '', on: true, broken: false, mine: true, builds: true, folder: '', loaded: 'yes' as const, pending: false, missing: ['glab'], leftOut: null, gaveUp: false, failure: null, log: '', commit: '' },
                programs: [{ name: 'git' as const, found: true }, { name: 'gh' as const, found: true }, { name: 'glab' as const, found: false }, { name: 'claude' as const, found: true }],
            },
            global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Link: true } },
        })
        const said = page.text().replace(/\s+/g, ' ')
        expect(said).toContain('Programs Reel uses')
        expect(said).toContain('If a terminal finds it, run reel login on there.')
        expect(said).not.toContain('Not found by a Reel started at login')
        expect(said.indexOf('For every project on this Mac')).toBeLessThan(said.indexOf('Programs Reel uses'))
    })
})

describe('Reel itself', () => {
    it('is asked about every few seconds, for what begins and ends with no event', () => {
        vi.useFakeTimers()
        live.asked = []
        mount(Machine, {
            props: {
                projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
                runs: [], now: '2026-12-25T14:00:00Z', notices, bot, reel: none,
                machine: { parallel: 1, spoken: '', documents: '', languages: [{ code: 'en', name: 'English', own: 'English' }, { code: 'ru', name: 'Russian', own: 'Русский' }], token: { state: 'saved' as const, saved: bot.saved, until: bot.saved, reason: '', commands: [] }, address: '', data: '' },
            },
            global: { stubs: { AppLayout: { template: '<div><slot /></div>' } } },
        })
        vi.advanceTimersByTime(7000)
        expect(live.asked).toEqual([['reel'], ['reel']])
        expect(live.only).toContain('reel')
        // Neither asks the programs again: a version takes a sandbox and an account may take the network.
        for (const only of [live.only, ...live.asked]) expect(only.filter((p) => p === 'programs' || p === 'answers')).toEqual([])
        vi.useRealTimers()
    })

    it('says that it is safe to stop when nothing is under way, and that there is no copy yet', () => {
        const said = text({})
        expect(said).toContain('Yes')
        expect(said).toContain('Nothing is under way that a stop would cut off.')
        expect(said).toContain('None')
        expect(said).toContain('keeps the last 20 in /data/backups.')
    })

    it('names what is under way, with a link to each run', () => {
        const page = itself({
            inTheWay: [
                under({}),
                under({ project: 'q', name: 'shop', task: 'fix-login', run: 'r2', stage: 'review', since: '2026-12-25T11:00:00Z' }),
                under({ kind: 'script', task: 'ship-it', run: 'r3', what: '.reel/hooks/announce.sh' }),
                under({ kind: 'dialog', task: '', run: '' }),
                under({ kind: 'dialog', task: 'add-tax', run: 'r4', stage: '' }),
                under({ kind: 'send', task: '', run: '', what: 'the team’s settings', since: '2026-12-25T13:59:50Z' }),
                under({ kind: 'leave', task: 'drop-it', run: 'r5', stage: '' }),
            ],
        })
        const said = page.text().replace(/\s+/g, ' ')
        expect(said).toContain('No')
        expect(said).toContain('payments-retry is at implement for 12 min.')
        expect(said).toContain('fix-login is at review in shop for 3 h.')
        expect(said).toContain('The script .reel/hooks/announce.sh of ship-it runs after its merge for 12 min.')
        expect(said).toContain('A dialog about a new task is open in app for 12 min.')
        expect(said).toContain('A conversation about a step of add-tax is open for 12 min.')
        expect(said).toContain('A change of the team’s settings is being sent in app for less than a minute.')
        expect(said).toContain('A document is being left out of what drop-it sends for 12 min.')
        expect(said).toContain('A stop now cuts the stage off.')
        expect(page.findAll('a').map((a) => a.attributes('href'))).toEqual(['/projects/p/runs/r1', '/projects/q/runs/r2', '/projects/p/runs/r3', '/projects/p/runs/r4', '/projects/p/runs/r5'])
    })

    it('says of work that is no stage only that a stop breaks it off', () => {
        expect(text({ inTheWay: [under({ kind: 'merge', stage: '' })] })).toContain('A stop now breaks off what is under way.')
    })

    it('shows the build and the last copy', () => {
        const said = text({ build: { commit: 'c0ec2d5', at: '2026-12-25T13:40:00Z', changed: true }, copy: { at: '2026-12-25T13:58:00Z', size: 148_000 } })
        expect(said).toContain('c0ec2d5')
        expect(said).toContain('with changes that are in no commit.')
        expect(said).toContain('148 KB')
        expect(said).toContain('The last 20 are in /data/backups.')
    })

    it('says the version of a Reel with no builds, and that it is no release', () => {
        const said = text({ build: { commit: 'c0ec2d5', at: '2026-12-25T13:40:00Z', changed: false, version: '0.0.0+c0ec2d5' } })
        expect(said).toContain('Version0.0.0+c0ec2d5')
        expect(said).toContain('Not a release.')
    })

    it('says that a build carries no version information', () => {
        expect(text({})).toContain('no data')
        expect(text({})).toContain('does not say which commit it was made from')
    })

    it('says why the copies cannot be told', () => {
        expect(text({ unread: 'The folder of the copies cannot be read.' })).toContain('cannot be read')
    })
})
