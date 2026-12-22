import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Artifact from './components/Artifact.vue'
import type { Artifact as Props } from './types'

const show = (artifact: Partial<Props>) =>
    mount(Artifact, {
        props: {
            artifact: { id: 'a', kind: 'specification', digest: '0123456789abcdef', size: 1, text: '', error: '', truncated: false, binary: false, gone: false, ...artifact },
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
})
