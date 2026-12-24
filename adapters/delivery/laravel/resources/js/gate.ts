/** What the parts of a gate share. */

/** A run of T4 that lays out alternatives has three texts at its gate, any other its design alone. */
export const holdsThree = (runClass: string, stages: { writes: string }[]) =>
    runClass === 'T4' && ['specification', 'alternatives'].every((kind) => stages.some((s) => s.writes === kind))

/** Brings a part of the page into sight and puts the focus there, with no address for it. */
export function jumpTo(id: string) {
    const part = document.getElementById(id)
    const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    part?.scrollIntoView?.({ behavior: still ? 'auto' : 'smooth', block: 'start' })
    part?.focus({ preventScroll: true })
}
