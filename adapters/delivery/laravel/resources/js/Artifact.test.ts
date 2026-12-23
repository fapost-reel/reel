import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Artifact from './components/Artifact.vue'
import type { Artifact as Props } from './types'

const show = (artifact: Partial<Props>) =>
    mount(Artifact, {
        props: {
            artifact: { id: 'a', kind: 'specification', digest: '0123456789abcdef', size: 1, text: '', error: '', truncated: false, binary: false, gone: false, pull: null, ...artifact },
        },
    })

describe('an artifact', () => {
    it('shows markup as text and builds no element from it', () => {
        const text = '<img src=x onerror=alert(1)><script>alert(2)</script>'
        const got = show({ text })
        expect(got.find('img').exists()).toBe(false)
        expect(got.find('script').exists()).toBe(false)
        expect(got.text()).toContain(text)
    })

    it('says why there is no text', () => {
        expect(show({ error: 'The content is lost.' }).text()).toContain('The content is lost.')
        expect(show({ binary: true }).text()).toContain('not UTF-8')
        expect(show({ text: 'start', truncated: true }).text()).toContain('first 200 KB')
    })

    it('links a pull request, with what was not sent', () => {
        const got = show({
            kind: 'pull_request',
            pull: { url: 'https://github.com/o/n/pull/7', number: 7, branch: 'reel/x-1', commit: 'abc123', local: false, leftOut: ['coverage.out'], version: { known: true, file: '', old: '', new: '' } },
        })
        const link = got.find('a')
        expect(link.attributes()).toMatchObject({ href: 'https://github.com/o/n/pull/7', target: '_blank', rel: 'noopener' })
        expect(got.text()).toContain('reel/x-1')
        expect(got.text()).toContain('abc123')
        expect(got.text()).toContain('coverage.out')
    })

    it('says how far a branch without a pull request got, with no link', () => {
        const pull = { url: '', number: 0, branch: 'reel/x-1', commit: 'abc123', local: false, leftOut: [], version: { known: true, file: '', old: '', new: '' } }
        const pushed = show({ kind: 'pull_request', pull })
        expect(pushed.find('a').exists()).toBe(false)
        expect(pushed.text()).toContain('No pull request was opened')
        expect(pushed.text()).toContain('reel/x-1')
        expect(show({ kind: 'pull_request', pull: { ...pull, local: true } }).text()).toContain('Nothing was sent')
    })

    it('shows the other outputs as text, with no link', () => {
        const got = show({ kind: 'change', text: 'reel-change 1 https://example.invalid' })
        expect(got.find('a').exists()).toBe(false)
        expect(got.text()).toContain('reel-change 1')
    })
})
