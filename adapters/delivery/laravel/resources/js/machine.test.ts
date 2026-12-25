import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import Machine from './pages/Machine.vue'
import type { Bot, Messages } from './settings'

const live = vi.hoisted(() => ({ only: [] as string[] }))
vi.mock('./socket', () => ({
    frameProps: ['notice'],
    useLive: ({ request }: { request: (part: object) => { only: string[] } }) => {
        live.only = request({}).only
        return ref('live')
    },
}))
enableAutoUnmount(afterEach)

const notices: Messages = { reason: '', mac: true, autopilot: true, manual: false, chat: { id: '42', name: 'Ada' }, telegram: null, desktop: null }
const bot: Bot = { state: 'saved', saved: '2026-12-25T09:00:00Z', reason: '' }

describe('This Mac under a live refresh', () => {
    it('asks for the messages again and shows what came', async () => {
        const page = mount(Machine, {
            props: {
                projects: [], project: { id: 'p', name: 'app', path: '/app' }, autopilot: { position: 'off' as const, suspended: '', reach: 'merge' as const },
                runs: [], decided: [], decidedCount: 0, now: '2026-12-25T14:00:00Z', notices, bot,
                machine: { parallel: 1, token: { state: 'saved' as const, saved: bot.saved, until: bot.saved, reason: '', commands: [] }, address: '', data: '' },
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
