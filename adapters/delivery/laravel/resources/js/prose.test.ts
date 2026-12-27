import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Prose from './components/Prose.vue'
import { body, parts, spans } from './prose'

const drawn = (text: string, leads: (to: string) => string | undefined = () => undefined) => mount({ components: { Prose }, setup: () => ({ parts: parts(text), leads }), template: '<div><Prose :parts="parts" :under="2" :leads="leads" /></div>' })

describe('the text of a document', () => {
    it('begins under the front matter', () => {
        expect(body('---\nid: a\n---\n# A\n\n---\nb\n')).toBe('# A\n\n---\nb\n')
        expect(body('# A\n')).toBe('# A\n')
        expect(body('---\nnever closed\n')).toBe('---\nnever closed\n')
    })

    it('is drawn by its headings, lists, code and tables', () => {
        const page = drawn('# A\n\nOne\ntwo.\n\n- a\n  goes on\n  - under it\n\n- b\n\n3. c\n\n```\nx  *y*\n```\n\n| K | V |\n|---|---|\n| `a|b` | c \\| d |\n| | e |\n')
        expect(page.find('h3').text()).toBe('A')
        expect(page.find('p').text()).toBe('One two.')
        expect(page.findAll('ul').length).toBe(2)
        expect(page.find('ul ul').text()).toBe('under it')
        expect(page.find('ul > li').text()).toContain('a goes on')
        expect(page.find('ol').attributes('start')).toBe('3')
        expect(page.find('pre').element.textContent).toBe('x  *y*')
        expect(page.findAll('td').map((c) => c.text())).toEqual(['a|b', 'c | d', '', 'e'])
    })

    it('never becomes markup of the page', () => {
        const page = drawn('<script>x</script> <b>bold</b> [a](javascript:alert(1)) <img src=x>\n')
        expect(page.element.querySelector('script, b, img, a')).toBeNull()
        expect(page.text()).toContain('<b>bold</b>')
    })

    it('leads only where the page says', () => {
        const page = drawn('[a](https://x.test) and [b](b.md)', (to) => (to.startsWith('https://') ? to : undefined))
        expect(page.findAll('a').map((a) => a.attributes('href'))).toEqual(['https://x.test'])
        expect(page.text()).toBe('a and b')
    })

    it('leaves a lone star, an underscore and an unclosed mark as they are', () => {
        for (const text of ['a * b * c', 'snake_case_name', '**open', '`open', '2*3*4 is'.replaceAll('*', ' * ')]) expect(spans(text)).toEqual([{ kind: 'text', text }])
    })

    it('ends for any text', () => {
        for (const text of ['|', '| a\n|-', '- ', '-', '>', '```', '    - a\n  - b\n- c', '1. a\n- b\n2. c', '***', '|a|\n|-|\n', '\n\n  \n']) expect(Array.isArray(parts(text))).toBe(true)
    })
})
