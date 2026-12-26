import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import SidePanel from './components/SidePanel.vue'
import records from './testdata/journal.json'
import type { JournalEvent, Stage } from './types'

vi.mock('@inertiajs/vue3', () => ({ Link: { props: ['href'], template: '<a :href="href"><slot /></a>' } }))

const run = records[0] as unknown as { root: string; stages: Stage[]; events: JournalEvent[] }
const show = (props: Partial<InstanceType<typeof SidePanel>['$props']> = {}) =>
    mount(SidePanel, { props: { events: run.events, stages: run.stages, older: false, live: true, history: [], root: run.root, repairs: 2, now: 0, ...props } })
const raw = (page: ReturnType<typeof show>) => page.findAll('button').find((b) => b.text() === 'Raw')!

describe('the journal on the page', () => {
    it('keeps the records as written behind Raw, each row unfolding on a press', async () => {
        const page = show()
        expect(page.find('.event-type').exists()).toBe(false)
        expect(raw(page).attributes('aria-pressed')).toBe('false')
        await raw(page).trigger('click')
        expect(raw(page).attributes('aria-pressed')).toBe('true')
        const rows = page.findAll('li')
        expect(rows).toHaveLength(run.events.length)
        expect(rows[0].find('.event-type').text()).toBe('checkout.left')
        // A button, so that Enter and Space press it as a click does.
        const row = rows[0].find('button')
        expect(row.attributes('aria-expanded')).toBe('false')
        await row.trigger('click')
        expect(row.attributes('aria-expanded')).toBe('true')
        expect(rows[0].classes()).toContain('open')
        expect(row.text()).toContain(run.events.at(-1)!.reason)
    })

    it('unfolds a stage and a long text by the keyboard, and leaves them so when a record arrives', async () => {
        const page = show({ events: run.events.slice(0, 40) })
        const stage = page.findAll('details.told').find((d) => d.text().includes('implement'))!
        expect(stage.find('summary').exists()).toBe(true)
        const element = stage.element as HTMLDetailsElement
        element.open = true
        await page.setProps({ events: run.events.slice(0, 44) })
        expect(page.findAll('details.told').some((d) => d.element === element)).toBe(true)
        expect(element.open).toBe(true)
        expect(stage.findAll('details summary').length).toBeGreaterThan(1)
        expect(stage.text()).toContain('cd /Users/ada/Projects/reel/domain/jigformat &&')
    })

    it('shows what runs now, and for how long', async () => {
        const at = '2026-01-01T12:00:00Z'
        const event = (seq: number, type: string, reason = '') => ({ seq, type, actor: 'reel', reason, at, node: 'v', attempt: 'a' })
        const stages = [{ name: 'verify', nodes: [{ id: 'v', status: 'running', attempts: [{ id: 'a', number: 1, status: 'running', span: { from: at, to: at, open: true, outcome: '' } }] }] }] as unknown as Stage[]
        const page = show({ stages, events: [event(1, 'attempt.scheduled'), event(2, 'executor.check', 'go test ./...')], now: Date.parse(at) + 220_000 })
        const summary = page.find('summary')
        expect(summary.text()).toContain('verify: running')
        expect(summary.text()).toContain('Now: go test ./..., 3m 40s')
        await page.setProps({ now: Date.parse(at) + 221_000 })
        expect(summary.text()).toContain('3m 41s')
    })
})
