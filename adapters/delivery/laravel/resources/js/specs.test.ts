import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { router } from '@inertiajs/vue3'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, ref, type Ref } from 'vue'
import answered from './specs.fixture.json?raw'
import type { Item, Read, SentSet, Spec } from './specs'
import Specs from './pages/Specs.vue'
import type { Forge } from './types'

const server = vi.hoisted(() => ({ ask: vi.fn(), connection: undefined as unknown as Ref<string> }))
vi.mock('./socket', () => ({ frameProps: ['now'], useLive: () => server.connection }))
vi.mock('./actions', async (original) => ({ ...(await original<typeof import('./actions')>()), ask: server.ask }))
vi.mock('@inertiajs/vue3', () => ({
    Link: { props: ['href'], template: '<a :href="href"><slot /></a>' },
    router: { post: vi.fn() },
    usePage: () => ({ url: '/' }),
}))
enableAutoUnmount(afterEach)

// The handler's own answer: a Go test holds the file to it.
const fixture = () => JSON.parse(answered) as Read
let answer: Read
beforeEach(() => {
    sessionStorage.clear()
    document.body.innerHTML = ''
    answer = fixture()
    server.connection = ref('live')
    vi.mocked(router.post).mockReset()
    server.ask.mockReset().mockImplementation(async () => structuredClone(answer))
    vi.useRealTimers()
})

const frame = {
    projects: [], project: { id: 'p', name: 'shop', path: '/shop' }, autopilot: { position: 'free' as const, suspended: '', reach: 'merge' as const },
    runs: [], now: '2026-12-25T09:05:00Z',
}
const layout = { template: '<div><slot name="title" /><slot /><slot name="dock" /></div>' }
async function show(forge?: Forge, set: SentSet | null = null) {
    const page = mount(Specs, { props: { ...frame, forge, set }, attachTo: document.body, global: { stubs: { AppLayout: layout } } })
    await flushPromises()
    return page
}
type Page = Awaited<ReturnType<typeof show>>
const button = (page: Page, name: string) => page.findAll('button').find((b) => b.text() === name)!
const item = (page: Page, title: string) => page.findAll('.item').find((i) => i.find('b').text() === title)!
const asked = () => server.ask.mock.calls.map((c) => c[0] as string)

describe('the specs page', () => {
    it('opens the first readable spec with its counts, its items and what is next', async () => {
        const page = await show()
        await page.findAll('.know-item').find((b) => b.find('b').text() === 'reel')!.trigger('click')
        expect(page.find('.spec-head h2').text()).toBe('Reel — a tool')
        expect(page.find('.spec-line').text()).toBe('3 of 7 done2 filed1 not filed1 fog1 merged, not checked')
        expect(item(page, 'Merged thing').find('.status').text()).toBe('Merged, not checked')
        expect(item(page, 'Going thing').find('.status').text()).toBe('Under way')
        expect(item(page, 'Filed thing').find('.why').text()).toBe('Wave 2 of the plan opens after wave 1. After Going thing.')
        expect(item(page, 'Free thing').find('.why').text()).toBe('Nothing holds it. Wave 1 is open.')
        expect(item(page, 'Far thing').find('.why').text()).toBe('Not clear enough to be a task yet.')
        expect(page.find('.spec-body').text()).toContain('Next in the plan: Free thing. Its wave is open.')
        expect(page.find('.spec-body').text()).toContain('Wave 3 entry “ghost” names no item.')
    })

    it('folds done items away until asked, and shuts a phase that only waits to be read', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Done thing')).toBeUndefined()
        await button(page, 'Show 1 done item').trigger('click')
        expect(item(page, 'Done thing').find('.status').text()).toBe('Done')
        expect(item(page, 'Old thing')).toBeUndefined()
        await page.findAll('.phase-head')[0]!.trigger('click')
        expect(item(page, 'Old thing').find('.status').text()).toBe('Done')
    })

    it('draws the text of a spec and of an item as text, never as markup', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Merged thing').find('.goal').text()).toBe('goal <script>x</script>')
        expect(page.find('.spec-head p').text()).toBe('Does <b>things</b>.')
        await button(page, 'Specification').trigger('click')
        expect(page.find('.spec-text').element.textContent).toBe(answer.specs[2]!.text)
        expect(document.querySelector('.specs script, .specs b b')).toBeNull()
    })

    it('says why one spec cannot be read and shows the others, and that an epic holds the progress', async () => {
        const page = await show()
        await page.findAll('.know-item')[0]!.trigger('click')
        expect(page.find('.spec-body').text()).toContain('broken cannot be shown')
        expect(page.find('.spec-body').text()).toContain('No roadmap.md.')
        await button(page, 'Read spec.md').trigger('click')
        expect(page.find('.spec-text').element.textContent).toBe('# B\n')
        await page.findAll('.know-item')[1]!.trigger('click')
        expect(page.find('.spec-body').text()).toContain('Progress is on the epic.')
        expect(page.find('.spec-body .meter, .phase-head').exists()).toBe(false)
    })

    it('says there are none, and that there are no waves', async () => {
        answer = { ...answer, specs: [] }
        expect((await show()).text()).toContain('No specifications yet')
        answer = fixture()
        answer.specs[2]!.hasWaves = false
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(page.text()).toContain('This roadmap has no waves.')
    })

    it('names the forge in its own words and keeps the newer reading when it is silent', async () => {
        const gitlab: Forge = { service: 'GitLab', request: 'merge request', tool: 'glab' }
        const page = await show(gitlab)
        answer = { ...answer, stale: true, why: 'no network', commit: 'c'.repeat(40) }
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(page.text()).toContain('GitLab did not answer. The page is as it was read before.')
        expect(page.text()).not.toContain('GitHub')
        expect(page.text()).toContain('commit abababa')
        await button(page, 'Try again').trigger('click')
        await flushPromises()
        expect(asked().at(-1)).toBe('/projects/p/specs/documents')
    })

    it.each(['on the first reading', 'after a fresh one'])('says an origin of no forge, %s, with the way out and nothing to try', async (when) => {
        const why = 'Origin is no repository of the forge: point origin of /shop at one.'
        if (when === 'on the first reading') answer = { ...answer, stale: true, noForge: true, why }
        const page = await show()
        answer = { ...answer, stale: true, noForge: true, why }
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        const banner = page.find('.banner.quiet')
        expect(banner.text()).toContain('Reel works with GitHub and GitLab, and does not recognize origin as either.')
        expect(banner.text()).toContain('This is the main branch as this Mac has it. Without them, choose the level Commit in Settings: your roadmap edits then stay in your repository. ' + why)
        expect(banner.find('a[href="/projects/p/settings"]').text()).toBe('Settings')
        expect(page.text()).not.toContain('did not answer')
        expect(button(page, 'Try again')).toBeUndefined()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(bar(page).text()).toContain('Nothing can be sent now.')
    })

    it('takes the news of the tasks from a reading the forge was silent for', async () => {
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        answer = { ...answer, stale: true, why: 'no network' }
        answer.specs[2]!.phases.flatMap((p) => p.items).find((i) => i.title === 'Going thing')!.paused = true
        await button(page, 'Roadmap').trigger('click')
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(item(page, 'Going thing').find('.status').text()).toBe('Paused')
        expect(page.text()).toContain('GitHub did not answer. The page is as it was read before.')
    })

    it('tells a finished run that is not merged and a state nobody can read from work to start', async () => {
        const items = answer.specs[2]!.phases.flatMap((p) => p.items)
        Object.assign(items.find((i) => i.title === 'Going thing')!, { run: 'completed', next: 'running' })
        Object.assign(items.find((i) => i.title === 'Filed thing')!, { status: '', next: 'running', unreadable: 'its state cannot be read: a/state: permission denied' })
        const page = await show()
        await page.findAll('.know-item')[2]!.trigger('click')
        expect(item(page, 'Going thing').find('.status').text()).toBe('Not merged yet')
        expect(item(page, 'Going thing').find('.why').text()).toContain('Its run in Reel is over. Its work is not merged yet.')
        expect(item(page, 'Filed thing').find('.status').text()).toBe('Cannot be read')
        expect(item(page, 'Filed thing').find('.why').text()).toContain('Its state cannot be read: a/state: permission denied.')
    })

    it('reads the tasks again at a live message and at the focus, and the main branch after a while', async () => {
        vi.useFakeTimers()
        const page = await show()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        window.dispatchEvent(new Event('focus'))
        vi.advanceTimersByTime(31_000)
        window.dispatchEvent(new Event('focus'))
        await flushPromises()
        const at = '/projects/p/specs/documents'
        expect(asked()).toEqual([at, at + '?live=1', at + '?live=1', at])
    })

    it('takes a full reading that a live message comes in the middle of, and keeps its failure', async () => {
        const page = await show()
        let answers: (read: Read) => void = () => {}
        server.ask.mockImplementationOnce(() => new Promise<Read>((done) => (answers = done)))
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await nextTick()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        answers({ ...answer, error: 'The default branch cannot be had.' })
        await flushPromises()
        await page.setProps({ now: '2026-12-25T09:05:02Z' })
        await flushPromises()
        expect(page.text()).toContain('The default branch cannot be had.')
    })

    it('asks git and the forge for nothing at a live message while nothing could be read', async () => {
        answer = { ...answer, error: 'The default branch cannot be had.' }
        const page = await show()
        await page.setProps({ now: '2026-12-25T09:05:01Z' })
        await flushPromises()
        expect(asked()).toEqual(['/projects/p/specs/documents'])
    })
})

const reel = () => answer.specs[2]!
const change = (title: string, more: Partial<Item>) => Object.assign(reel().phases.flatMap((p) => p.items).find((i) => i.title === title)!, more)
const change2 = (more: Partial<Spec>) => Object.assign(reel(), more)

async function onReel(forge?: Forge, set: SentSet | null = null) {
    const page = await show(forge, set)
    await page.findAll('.know-item')[2]!.trigger('click')
    return page
}
const act = (page: Page, title: string) => item(page, title).find('.act button')
const acts = (page: Page) => page.findAll('.act button').map((b) => b.element.closest('.item')!.querySelector('b')!.textContent + ': ' + b.text())
const press = async (page: Page, title: string) => act(page, title).trigger('click')
const form = (page: Page) => page.find('.file-form')
const field = (page: Page, name: string) => page.find<HTMLInputElement>(`.file-form [name="${name}"]`)
const inForm = (page: Page, name: string) => page.findAll('.file-form button').find((b) => b.text() === name)!
const add = async (page: Page) => inForm(page, 'Add to the changes').trigger('click')
const bar = (page: Page) => page.find('.road-bar')
const send = (page: Page) => page.find<HTMLButtonElement>('.road-bar .btn.primary')
const posted = () => vi.mocked(router.post).mock.calls.map(([path, data]) => [path, data])
async function answers(errors?: Record<string, string>) {
    const options = vi.mocked(router.post).mock.lastCall![2]!
    if (errors) options.onError!(errors)
    else options.onSuccess!({} as never)
    options.onFinish!({} as never)
    await flushPromises()
}
const sent = (more: Partial<SentSet> = {}): SentSet => ({
    id: 's1', state: 'waiting', underWay: true, reason: '', url: 'https://github.com/o/r/pull/95', number: 95, branch: 'task/roadmap-1',
    command: '', at: '2026-12-25T09:03:00Z', changedAt: '2026-12-25T09:03:00Z',
    edits: [{ spec: 'reel', handle: 'h:Free thing', action: 'file', task: 'free-thing' }], ...more,
})

describe('editing a roadmap on the specs page', () => {
    it('offers to file what is not filed and to check what is merged, and nothing else', async () => {
        const page = await onReel()
        expect(acts(page)).toEqual(['Merged thing: Check it', 'Free thing: File a task', 'Far thing: File a task'])
    })

    it('offers nothing over a branch that is old, when nothing can be sent, for a blocked roadmap or a text that cannot go back', async () => {
        for (const [give, says] of [
            [() => Object.assign(answer, { stale: true, why: 'no network' }), 'did not answer'],
            [() => Object.assign(answer, { unsendable: 'The team runs scripts before a pull request.' }), 'The team runs scripts before a pull request.'],
            [() => change2({ blocked: 'the branch spec/reel on the forge has commits that the default branch lacks' }), 'the branch spec/reel on the forge has commits that the default branch lacks'],
        ] as const) {
            answer = fixture()
            give()
            const page = await onReel()
            expect(acts(page)).toEqual([])
            expect(page.text()).toContain(says)
            page.unmount()
        }
        answer = fixture()
        change('Free thing', { text: '' })
        expect(act(await onReel(), 'Free thing').exists()).toBe(false)
    })

    it('gives no button on an item an earlier set holds, and says where it stands', async () => {
        change('Free thing', { held: { action: 'file', task: 'free-thing', url: 'https://github.com/o/r/pull/95', number: 95, branch: 'task/x', underWay: false } })
        change('Merged thing', { held: { action: 'check', task: 'merged', url: '', number: 0, branch: 'task/roadmap-9', underWay: false } })
        const page = await onReel()
        expect(acts(page)).toEqual(['Far thing: File a task'])
        const free = item(page, 'Free thing')
        expect(free.find('code').text()).toBe('free-thing')
        expect(free.find('.why').text()).toContain('The roadmap names it once pull request #95 is merged.')
        expect(free.find('.why a').attributes('href')).toBe('https://github.com/o/r/pull/95')
        expect(item(page, 'Merged thing').find('.why').text()).toContain('The check is on its way on branch task/roadmap-9.')
    })

    it('files a task from the item with what the form says, and keeps the choice in the tab', async () => {
        let page = await onReel()
        expect(send(page).element.disabled).toBe(true)
        await press(page, 'Free thing')
        expect(act(page, 'Free thing').text()).toBe('Close')
        expect(field(page, 'title').element.value).toBe('Free thing')
        expect(field(page, 'id').element.value).toBe('free-thing')
        expect(field(page, 'goal').element.value).toBe('Goal.')
        expect(form(page).find('[aria-label="Priority"] [aria-pressed="true"]').text()).toBe('4')
        expect(form(page).text()).toContain('Spec: .ai/specs/reel/ — Phase 1')
        await field(page, 'title').setValue('Freer thing')
        expect(field(page, 'id').element.value).toBe('freer-thing')
        await field(page, 'id').setValue('mine')
        await field(page, 'title').setValue('Free thing')
        expect(field(page, 'id').element.value).toBe('mine')
        await form(page).findAll('[aria-label="Priority"] button')[2]!.trigger('click')
        await add(page)
        expect(form(page).exists()).toBe(false)
        expect(act(page, 'Free thing').text()).toBe('Chosen')
        expect(item(page, 'Free thing').find('.why').text()).toContain('Will be filed as mine, priority 2.')
        await press(page, 'Merged thing')
        expect(bar(page).text()).toContain('1 task to file, 1 item to check. The tasks go into the queue at once, the roadmap goes as one pull request.')
        expect(send(page).text()).toBe('Send 2 changes')

        page.unmount()
        page = await onReel()
        expect(act(page, 'Free thing').text()).toBe('Chosen')
        expect(act(page, 'Merged thing').text()).toBe('Chosen')
        // Chosen again takes a check back; a filing is opened, and leaving it takes it back.
        await press(page, 'Merged thing')
        await press(page, 'Free thing')
        expect(field(page, 'id').element.value).toBe('mine')
        await inForm(page, 'Leave it').trigger('click')
        expect(send(page).text()).toBe('Send changes')
        expect(sessionStorage.length).toBe(0)
    })

    it('says for each name an item waits for whether the queue can hold the task back for it', async () => {
        change('Free thing', { after: ['filed thing', 'Far thing', 'Going thing', 'Merged thing', 'no such'] })
        change('Filed thing', { queued: true })
        const page = await onReel()
        await press(page, 'Free thing')
        const waits = () => form(page).findAll('.waits li').map((l) => l.text())
        const cannot = 'so the queue cannot hold this task back for it, and the autopilot may start it too early.'
        expect(waits()).toEqual([
            'filed thing: waits for filed.',
            'Far thing is not filed, ' + cannot + ' File that one in the same set.',
            'Going thing is not in the queue, ' + cannot,
            'Merged thing is merged: nothing to wait for.',
            'no such names no one item here, ' + cannot,
        ])
        await inForm(page, 'Leave it').trigger('click')
        await press(page, 'Far thing')
        await add(page)
        await press(page, 'Free thing')
        expect(waits()[1]).toBe('Far thing, filed with it as far-thing.')
        await add(page)
        send(page).element.click()
        await flushPromises()
        const items = (posted()[0]![1] as { items: { handle: string; after: unknown[] }[] }).items
        // The server drops a wait the queue cannot hold: a started task's among them.
        expect(items.find((i) => i.handle === 'h:Free thing')!.after).toEqual([{ task: 'filed' }, { task: 'far-thing' }, { task: 'going' }])
    })

    it('offers the unnamed tasks first and warns before a second one is filed', async () => {
        change2({ unnamed: ['stray'] })
        const page = await onReel()
        await press(page, 'Free thing')
        expect(form(page).text()).toContain('Tasks filed for this roadmap that no item names: stray. Link one instead of filing a second.')
        await inForm(page, 'One that is there').trigger('click')
        expect(field(page, 'title').exists()).toBe(false)
        await inForm(page, 'stray').trigger('click')
        expect(field(page, 'linked').element.value).toBe('stray')
        await add(page)
        expect(item(page, 'Free thing').find('.why').text()).toContain('Will be linked to stray.')
        expect(bar(page).text()).toContain('1 task to link.')
        await press(page, 'Far thing')
        expect(form(page).text()).not.toContain('no item names')
    })

    it('sends each edit with the item as it was shown, and takes the sent ones off', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        await press(page, 'Merged thing')
        await send(page).trigger('click')
        expect(posted()).toEqual([['/projects/p/specs/send', { spec: 'reel', items: [
            { handle: 'h:Free thing', text: 'Free thing — goal', phase: 1, checked: false, task: '', action: 'file', title: 'Free thing', id: 'free-thing', goal: 'Goal.', priority: 4, after: [], linked: '' },
            { handle: 'h:Merged thing', text: '`merged` — Merged thing — goal <script>x</script>', phase: 1, checked: false, task: 'merged', action: 'check', title: '', id: '', goal: '', priority: 0, after: [], linked: '' },
        ] }]])
        server.ask.mockClear()
        await answers()
        expect(send(page).text()).toBe('Send changes')
        expect(asked()).toEqual(['/projects/p/specs/documents'])
    })

    it('says what a refused sending was refused for and keeps the choices', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        for (const [errors, says] of [
            [{ changed: 'h:Free thing' }, 'Nothing was sent: “Free thing” changed since you read it.'],
            [{ held: 'h:Free thing' }, 'Nothing was sent: “Free thing” was changed in an earlier set that is not done with.'],
            [{ roadmap: 'The id is taken.' }, 'The changes were not sent. The id is taken.'],
        ] as const) {
            await send(page).trigger('click')
            await answers(errors)
            expect(page.find('.banner.fails').text()).toContain(says)
            expect(page.text()).not.toContain('Nothing was done')
            expect(send(page).text()).toBe('Send 1 change')
        }
    })

    it('drops the filings whose tasks are there when the roadmap alone was not sent, and says so', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        await press(page, 'Merged thing')
        await send(page).trigger('click')
        await answers({ filed: 'The task free-thing is filed and in the queue; the roadmap was not sent: no forge.' })
        const said = page.find('.banner.fails').text()
        expect(said).toContain('The tasks are filed, the roadmap was not sent.')
        expect(said).toContain('the roadmap was not sent: no forge.')
        expect(said).toContain('Link each to its item')
        expect(said).not.toContain('Nothing was')
        expect(act(page, 'Free thing').text()).toBe('File a task')
        expect(send(page).text()).toBe('Send 1 change')
    })

    it('keeps what was not made when only some tasks were, and takes off a filing whose task is there', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        await press(page, 'Far thing')
        await add(page)
        await send(page).trigger('click')
        change2({ unnamed: ['free-thing'] })
        await answers({ saved: 'The task is saved, and not in the queue: free-thing: disk full.' })
        const said = page.find('.banner.fails').text()
        expect(said).toContain('Tasks were made, the roadmap was not sent.')
        expect(said).toContain('not in the queue: free-thing: disk full.')
        expect(said).not.toContain('Nothing was')
        expect(said).not.toContain('Your choices are kept')
        expect(page.findAll('.banner.quiet').map((b) => b.text()).join(' ')).toContain('Your choice on “Free thing” was taken off: a task of that id is filed already, so link it.')
        expect(act(page, 'Free thing').text()).toBe('File a task')
        expect(act(page, 'Far thing').text()).toBe('Chosen')
    })

    it('takes off a choice whose item changed, and says which and why', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        await press(page, 'Far thing')
        await add(page)
        await press(page, 'Merged thing')
        change('Free thing', { text: 'Free thing — another goal' })
        change('Far thing', { held: { action: 'file', task: 'far', url: '', number: 0, branch: 'b', underWay: false } })
        reel().phases[1]!.items = reel().phases[1]!.items.filter((i) => i.title !== 'Merged thing')
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        const said = page.findAll('.banner.quiet').map((b) => b.text()).join(' ')
        expect(said).toContain('Your choice on “Free thing” was taken off: it was changed.')
        expect(said).toContain('Your choice on “Far thing” was taken off: an earlier set holds it.')
        expect(said).toContain('Your choice on “Merged thing” was taken off: it is not there any more, or its text was changed.')
        expect(send(page).text()).toBe('Send changes')
    })

    it('keeps the choices over a reading that is old', async () => {
        const page = await onReel()
        await press(page, 'Free thing')
        await add(page)
        answer = { ...fixture(), stale: true, why: 'no network' }
        reel().phases = []
        server.connection.value = 'reconnecting'
        await nextTick()
        server.connection.value = 'live'
        await flushPromises()
        expect(send(page).text()).toBe('Send 1 change')
        expect(send(page).element.disabled).toBe(true)
    })

    it('shows where the last set got, and holds its items before the next reading', async () => {
        const page = await onReel(undefined, sent())
        const banner = () => page.find('.set-change').text()
        expect(banner()).toContain('1 change is waiting to be merged')
        expect(banner()).toContain('The tasks are in the queue already. Reel waits for the checks of the pull request, then merges it.')
        expect(page.find('.set-change a').attributes('href')).toBe('https://github.com/o/r/pull/95')
        expect(acts(page)).toEqual([])
        expect(item(page, 'Free thing').find('code').text()).toBe('free-thing')
        expect(send(page).element.disabled).toBe(true)
        expect(bar(page).text()).toContain('The last changes are still under way.')
        server.ask.mockClear()
        await page.setProps({ set: sent({ state: 'merged', underWay: false }) })
        await flushPromises()
        expect(asked()).toEqual(['/projects/p/specs/documents'])
        expect(banner()).toContain('1 change is merged')
        for (const [more, title, says] of [
            [{ state: 'opened', reason: 'At this level you merge it yourself.' }, 'The pull request is left open', 'At this level you merge it yourself.'],
            [{ state: 'pushed' }, 'The branch is pushed', 'task/roadmap-1'],
            [{ state: 'kept', command: 'git merge task/roadmap-1' }, 'The branch stayed in your repository', 'git merge task/roadmap-1'],
            [{ state: 'failed', reason: '<b>no</b>' }, 'The changes were not sent through', '<b>no</b>'],
            [{ state: 'sending', underWay: true }, 'Sending 1 change', 'Reel is taking'],
        ] as const) {
            answer.holding = ['s1']
            await page.setProps({ set: sent({ underWay: false, ...more }) })
            await flushPromises()
            expect(banner()).toContain(title)
            expect(banner()).toContain(says)
        }
        answer.holding = []
        await page.setProps({ set: sent({ state: 'merged', underWay: false, changedAt: '2026-12-20T09:00:00Z' }) })
        await flushPromises()
        expect(page.find('.set-change').exists()).toBe(false)
    })
})
