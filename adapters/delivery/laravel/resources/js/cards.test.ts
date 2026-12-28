import { afterEach, beforeEach, describe, expect, it } from 'vitest'

// convention-interface-style: a section is a card with room around it.
const sheets = import.meta.glob<string>('../css/*.css', { query: '?raw', import: 'default', eager: true })
const sheet = (name: string) => sheets[`../css/${name}.css`]

describe('The cards of a page', () => {
    let style: HTMLStyleElement
    beforeEach(() => {
        style = document.createElement('style')
        // As the page loads them: the cards first, the file of a page after them.
        style.textContent = ['tokens', 'cards', 'queue', 'projects'].map(sheet).join('\n')
        document.head.append(style)
    })
    afterEach(() => {
        style.remove()
        document.body.innerHTML = ''
    })
    const said = (selector: string) => getComputedStyle(document.querySelector(selector)!)

    it('have no line under the last row, where the frame is', () => {
        document.body.innerHTML = `<div class="queue"><section><h2 class="queue-head">P1</h2>
            <ol><li class="queue-row" id="first"></li><li class="queue-row" id="last"></li></ol></section></div>`
        expect(said('#first').borderBottomWidth).toBe('1px')
        expect(said('#last').borderBottomWidth).toBe('0px')
    })

    it('keep the whole frame of a project that is being connected', () => {
        document.body.innerHTML = '<div class="content"><section class="cn-rows"><h2></h2><ul class="projects"><li class="project"></li></ul></section></div>'
        expect(said('.project').borderBottomWidth).toBe('1px')
    })

    it('leave the board of the queue as high as the page', () => {
        document.body.innerHTML = '<div class="queue as-board"><div class="board"></div></div>'
        const { flexGrow, flexShrink, minHeight } = said('.board')
        expect({ flexGrow, flexShrink, minHeight }).toEqual({ flexGrow: '1', flexShrink: '1', minHeight: '0' })
    })
})
