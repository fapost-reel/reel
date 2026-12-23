import { describe, expect, it } from 'vitest'
import { taskId } from './taskId'

describe('the id made of a title', () => {
    it('is lower case words with single dashes and no dash at the ends', () => {
        expect(taskId('  Show the Autopilot -- level! ')).toBe('show-the-autopilot-level')
        expect(taskId('Версия 2.0')).toBe('versiya-2-0')
    })

    // й, ё and ї are a letter and a mark once decomposed, so they are read before marks go.
    it('transliterates Russian and Ukrainian letters before marks are stripped', () => {
        expect(taskId('Йод ёж щука')).toBe('yod-ezh-shchuka')
        expect(taskId('Їжак є ґанок і м’яч')).toBe('yizhak-ye-ganok-i-myach')
        expect(taskId('Йод'.normalize('NFD'))).toBe('yod')
        expect(taskId('Объявить подъезд')).toBe('obyavit-podezd')
    })

    it('loses diacritics, not letters', () => {
        expect(taskId('Crème brûlée à la Zürich')).toBe('creme-brulee-a-la-zurich')
    })

    it('is at most 60 characters, cut at a word', () => {
        const id = taskId('alpha bravo charlie delta echo foxtrot golf hotel india juliett kilo')
        expect(id).toBe('alpha-bravo-charlie-delta-echo-foxtrot-golf-hotel-india')
        expect(taskId('alpha bravo charlie delta echo foxtrot golf hotel indiana abc zzz')).toBe('alpha-bravo-charlie-delta-echo-foxtrot-golf-hotel-indiana')
        expect(taskId('x'.repeat(80))).toBe('x'.repeat(60))
        expect(taskId('a'.repeat(59) + ' bcd')).toBe('a'.repeat(59))
    })

    it('is empty when the title has no letter it can use', () => {
        expect(taskId('')).toBe('')
        expect(taskId(' — !? ')).toBe('')
        expect(taskId('日本語')).toBe('')
    })
})
