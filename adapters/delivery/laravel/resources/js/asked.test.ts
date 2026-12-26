import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { answersIn, questionsIn } from './asked'
import Artifact from './components/Artifact.vue'

const file = (kind: string, text: string) => ({ id: 'i', kind, digest: '0123456789', text, error: '', gone: false, truncated: false, binary: false, size: 1, pull: null })
const show = (kind: string, text: string) => mount(Artifact, { props: { artifact: file(kind, text) } })
const questions = JSON.stringify({ questions: [{ id: 'q1', text: 'Which <b>way</b>?', options: ['short', 'long'], recommended: 'short', reason: 'less to break' }] })
const answers = JSON.stringify({ answers: [{ id: 'q1', choice: 'long', reason: 'it lasts' }] })

describe('what a stage asked and was answered', () => {
    it('is read as questions and answers, as text', () => {
        const asked = show('questions', questions)
        expect(asked.find('h4').text()).toBe('Which <b>way</b>?')
        expect(asked.findAll('li').map((o) => [o.text(), o.classes('recommended')])).toEqual([['short recommended', true], ['long', false]])
        expect(asked.text()).toContain('Why: less to break')
        expect(asked.find('pre').exists()).toBe(false)
        const answered = show('answers', answers)
        expect(answered.find('dt').text()).toBe('q1')
        expect(answered.find('dd').text()).toContain('long')
        expect(answered.find('dd').text()).toContain('Why: it lasts')
    })

    it('is shown as it is where the file has another form, so that nothing is hidden', () => {
        for (const odd of ['', 'no json', '[]', '{"questions":[]}', '{"questions":[{"text":"no options"}]}', '{"questions":"q"}']) {
            expect(questionsIn(odd)).toBeNull()
            expect(show('questions', odd).find('pre').element.textContent).toBe(odd)
        }
        for (const odd of ['{"answers":[{"id":"q1"}]}', '{"answers":[null]}']) expect(answersIn(odd)).toBeNull()
    })

    it('is asked for only of its own kind', () => {
        expect(show('analysis', questions).find('pre').exists()).toBe(true)
    })
})
