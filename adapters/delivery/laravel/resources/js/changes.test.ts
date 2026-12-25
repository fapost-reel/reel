import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { computed } from 'vue'
import Paused from './components/Paused.vue'
import { forgeKey, forgeWords } from './forge'
import { day, minutes } from './format'
import type { Changes, Run, Waiting } from './types'

enableAutoUnmount(afterEach)
afterEach(() => vi.unstubAllGlobals())

const paused = '2026-12-23T14:02:00Z'
const fetchedAt = '2026-12-23T13:40:00Z'
const stamp = day(fetchedAt) + ' ' + minutes(Date.parse(fetchedAt))
const waiting: Waiting = { need: 'paused', reason: 'paused', stage: 'review', node: 'n3', stop: 9, raised: '', higher: false, questions: [], error: '' }
const run = { mode: 'autopilot', pause: { by: 'you', at: paused, why: 'waiting for the API decision', honoured: true, since: paused } } as unknown as Run

const nothing: Changes = {
    error: '', stop: 9,
    main: { state: 'known', commits: 0, asOf: fetchedAt },
    same: { state: 'known', names: [] },
    knowledge: { state: 'known', names: [] },
    files: { state: 'same', names: [] },
}
const answer = (over: Partial<Changes> = {}): Changes => ({ ...nothing, ...over })

let answers: (Changes | Error)[]
const fetched = vi.fn(async (_path: string) => {
    const next = answers.shift()
    if (!next || next instanceof Error) throw next ?? new Error('down')
    return { ok: true, json: async () => next }
})

function show(got: (Changes | Error)[], provide = {}) {
    answers = got
    fetched.mockClear()
    vi.stubGlobal('fetch', fetched)
    return mount(Paused, {
        props: { run, waiting, busy: false, clock: Date.parse(paused) + 49 * 3_600_000, address: '/projects/p/runs/r' },
        global: { provide },
    })
}
async function seen(got: (Changes | Error)[], provide = {}) {
    const page = show(got, provide)
    await flushPromises()
    return page
}
const row = (page: Awaited<ReturnType<typeof seen>>, label: string) => {
    const at = page.findAll('dt').findIndex((t) => t.text() === label)
    return at < 0 ? undefined : page.findAll('dd')[at].text().replace(/\s+/g, ' ')
}
const buttons = (page: Awaited<ReturnType<typeof seen>>) => page.findAll('button').map((b) => b.text())
const all = 'Nothing changed since then: not on main, in the knowledge or in the files of this run.'

describe('what changed during a pause', () => {
    it('asks apart from the page, and Resume does not wait', async () => {
        const page = show([nothing])
        await page.vm.$nextTick()
        expect(page.text()).toContain('Looking at what changed since then. This takes a few seconds.')
        expect(page.text()).not.toContain(all)
        await page.find('button').trigger('click')
        expect(page.emitted('act')).toEqual([['resume', { node: 'n3', stop: 9 }]])
        await flushPromises()
        expect(fetched.mock.calls[0][0]).toBe('/projects/p/runs/r/changes')
    })

    it('counts a pause of days in days', async () => {
        expect((await seen([nothing])).text()).toContain('Paused before review, 2 days')
    })

    it('tells what changed', async () => {
        const page = await seen([answer({
            main: { state: 'known', commits: 7, asOf: fetchedAt },
            same: { state: 'known', names: ['export.go', 'export_test.go'] },
            knowledge: { state: 'known', names: ['.ai/knowledge/RULES.md', '.ai/knowledge/features/export.md'] },
            files: { state: 'different', names: ['export.go'] },
        })])
        expect(page.text()).toContain('Since then')
        expect(row(page, 'Main')).toBe('7 commits this run does not have.')
        expect(row(page, 'Same files')).toBe('Changed in this run and on main: export.go, export_test.go. The merge may conflict.')
        expect(row(page, 'Knowledge')).toBe('Different on main now: RULES.md, features/export.md. This run goes on with the text it began with.')
        expect(row(page, 'Files of the run')).toBe('You or another program changed export.go during the pause.')
        expect(buttons(page)).toEqual(['Resume'])
    })

    it('says in one line that nothing changed, only when every part is known and empty', async () => {
        const page = await seen([nothing])
        expect(page.text()).toContain(all)
        expect(page.find('dl').exists()).toBe(false)
        expect((await seen([answer({ same: { state: 'none', names: [] } })])).text()).toContain(all)

        const short: Partial<Changes>[] = [
            { main: { state: 'silent', commits: 0, asOf: fetchedAt } },
            { main: { state: 'unasked', commits: null, asOf: '' } },
            { main: { state: 'level', commits: null, asOf: '' } },
            { main: { state: 'no_origin', commits: null, asOf: '' } },
            { main: { state: 'fetching', commits: null, asOf: '' } },
            { main: { state: 'unknown', commits: null, asOf: '' } },
            { main: { state: 'known', commits: 1, asOf: fetchedAt } },
            { same: { state: 'unknown', names: [] } },
            { knowledge: { state: 'unknown', names: [] } },
            { files: { state: 'unknown', names: [] } },
            { files: { state: 'unkept', names: [] } },
            { files: { state: 'different', names: [] } },
        ]
        for (const over of short) expect((await seen([answer(over)])).text(), JSON.stringify(over)).not.toContain('Nothing changed')
    })

    it('compares with what is known when the forge is silent, and says so', async () => {
        const page = await seen([answer({ main: { state: 'silent', commits: 2, asOf: fetchedAt } })])
        expect(row(page, 'Main')).toBe('GitHub did not answer. As of ' + stamp + ': 2 commits this run does not have.')
        expect(row(page, 'Same files')).toBe('None, as of the same time.')
        expect(row(page, 'Knowledge')).toBeUndefined()
        expect(row(page, 'Files of the run')).toBe('Not changed.')
        expect(page.text()).toContain('You can resume without waiting for this.')
        expect(buttons(page)).toEqual(['Resume', 'Ask again'])
    })

    it('says of each part why it is not known, in the words of the forge', async () => {
        const gitlab = { [forgeKey as symbol]: computed(() => forgeWords({ service: 'GitLab', request: 'merge request', tool: 'glab' })) }
        const unknown = { names: [], state: 'unknown' as const }
        const main = async (state: Changes['main']['state'], commits: number | null = null) =>
            row(await seen([answer({ main: { state, commits, asOf: '' }, same: unknown, knowledge: unknown, files: unknown })], gitlab), 'Main')
        expect(await main('silent')).toBe('Not known: GitLab did not answer.')
        expect(await main('silent', 1)).toBe('GitLab did not answer. As Reel last saw it: 1 commit this run does not have.')
        expect(await main('unasked')).toBe('Not known: Reel could not ask GitLab. Check the account of this project in its settings.')
        expect(await main('level')).toBe('Not known: at the level Commit Reel does not ask GitLab.')
        expect(await main('no_origin')).toBe('Not known: origin names no repository of a forge.')
        expect(await main('fetching')).toBe('Reel is still fetching main. Ask again in a moment.')
        expect(await main('unknown')).toBe('Not known.')
        const page = await seen([answer({ main: { state: 'level', commits: null, asOf: '' }, same: unknown, knowledge: unknown, files: unknown })])
        for (const label of ['Same files', 'Knowledge']) expect(row(page, label)).toBe('Not known.')
        expect(row(page, 'Files of the run')).toBe('Not known: Reel could not read them.')
    })

    it('offers to ask again only where that may help', async () => {
        const page = await seen([answer({ files: { state: 'unkept', names: [] } })])
        expect(row(page, 'Files of the run')).toBe('Not known: Reel did not note them when the pause began.')
        expect(buttons(page)).toEqual(['Resume'])
        expect(buttons(await seen([answer({ files: { state: 'unknown', names: [] } })]))).toEqual(['Resume', 'Ask again'])
    })

    it('calls a document of an old copy no news of now', async () => {
        const page = await seen([answer({ main: { state: 'silent', commits: null, asOf: '' }, knowledge: { state: 'known', names: ['.ai/knowledge/RULES.md'] } })])
        expect(row(page, 'Knowledge')).toBe('Different on main as Reel last saw it: RULES.md. This run goes on with the text it began with.')
    })

    it('names five files and counts the rest, each name as the text it is', async () => {
        const names = ['with space.go', 'a "quoted".go', 'line\nbreak.go', 'файл.go', '<img src=x>.go', 'six.go', 'seven.go']
        const page = await seen([answer({ files: { state: 'different', names } })])
        const code = page.findAll('dd code').map((c) => c.element.textContent)
        expect(code).toEqual(names.slice(0, 5))
        expect(row(page, 'Files of the run')).toContain('and 2 more during the pause.')
        expect(page.find('img').exists()).toBe(false)
        expect(row(await seen([answer({ files: { state: 'different', names: [] } })]), 'Files of the run'))
            .toBe('You or another program changed files during the pause.')
    })

    it('looks again when the window gets the focus, and shows no old answer as fresh', async () => {
        const page = await seen([nothing, new Error('down')])
        window.dispatchEvent(new Event('focus'))
        await page.vm.$nextTick()
        expect(page.text()).not.toContain('Nothing changed')
        await flushPromises()
        expect(fetched).toHaveBeenCalledTimes(2)
        expect(page.text()).toContain('could not be read')
        expect(page.text()).not.toContain('Nothing changed')
        expect(buttons(page)).toEqual(['Resume', 'Ask again'])
    })

    it('shows no answer of another pause, and asks of the new one', async () => {
        const stale = await seen([answer({ stop: 4 })])
        expect(stale.text()).not.toContain('Nothing changed')
        const page = await seen([nothing, answer({ stop: 12, files: { state: 'unknown', names: [] } })])
        await page.setProps({ waiting: { ...waiting, stop: 12 } })
        await flushPromises()
        expect(fetched).toHaveBeenCalledTimes(2)
        expect(page.text()).not.toContain('Nothing changed')
        expect(row(page, 'Files of the run')).toBe('Not known: Reel could not read them.')
    })

    it('says why nothing can be told', async () => {
        const page = await seen([answer({ error: 'Reel is still starting: ask again in a moment.' })])
        expect(page.find('[role="alert"]').text()).toBe('Reel is still starting: ask again in a moment.')
        expect(page.find('dl').exists()).toBe(false)
    })
})
