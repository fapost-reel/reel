import type { DocumentKind } from './types'

/** What the parts of a gate share. */

export const documentNames: Record<DocumentKind, string> = { specification: 'Specification', alternatives: 'Alternatives', design: 'Design' }

/** A run of T4 that lays out alternatives has three texts at its gate, any other its design alone. */
export const holdsThree = (runClass: string, stages: { writes: string }[]) =>
    runClass === 'T4' && ['specification', 'alternatives'].every((kind) => stages.some((s) => s.writes === kind))
