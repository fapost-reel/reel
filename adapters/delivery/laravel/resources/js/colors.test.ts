import { describe, expect, it } from 'vitest'

// convention-interface-style: a colour is a name from tokens.css, the same names in both themes.
const sources = import.meta.glob<string>(['./**/*.{vue,ts}', '../css/*.css', '!./colors.test.ts'], {
    query: '?raw', import: 'default', eager: true,
})
const colour = /#[0-9a-f]{3,8}\b|\b(rgb|rgba|hsl|hsla)\(/gi
const tokens = () => sources['../css/tokens.css']
const colours = (css: string) => [...css.matchAll(/(--[\w-]+)\s*:\s*(#[0-9a-f]+)/gi)].map((m) => [m[1], m[2].toUpperCase()])

describe('colours', () => {
    it('are written in tokens.css only', () => {
        expect(Object.keys(sources).length).toBeGreaterThan(20)
        const found = Object.entries(sources)
            .filter(([file]) => file !== '../css/tokens.css')
            .flatMap(([file, text]) => (text.match(colour) ?? []).map((c) => file + ' ' + c))
        expect(found).toEqual([])
    })

    it('have the same names in both themes', () => {
        const [light, dark] = tokens().split('prefers-color-scheme:dark').map((part) => colours(part).map(([name]) => name))
        expect(light.length).toBeGreaterThan(20)
        expect(dark).toEqual(light)
    })

    it('of the bars are those of the convention', () => {
        const [light, dark] = tokens().split('prefers-color-scheme:dark').map((part) => Object.fromEntries(colours(part)))
        expect(light).toMatchObject({ '--clip': '#788396', '--clipr': '#088FA5', '--clipf': '#C6334F', '--clipw': '#B3750E' })
        expect(dark).toMatchObject({ '--clip': '#778195', '--clipr': '#17A2B8', '--clipf': '#D25A74', '--clipw': '#BD8420' })
    })
})
