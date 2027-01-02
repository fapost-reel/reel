import { forgeWords, type ForgeWords } from './forge'
import type { Level, OwnChecks } from './types'

/** The levels as a person is shown them, in the order they are offered. */
export const levels = (forge: ForgeWords = forgeWords()): { level: Level; name: string }[] => [
    { level: 'ask', name: 'Show me first' },
    { level: 'commit', name: 'Commit' },
    { level: 'branch', name: 'Branch' },
    { level: 'pull_request', name: forge.Request },
    { level: 'merge', name: 'Merge' },
]

/** What a level means for the two kinds of run: the autopilot's, and one a person starts. */
export function levelMeans(level: Level): string {
    switch (level) {
        case 'commit':
            return 'Nothing leaves this machine.'
        case 'ask':
            return 'Every run shows what it would send and waits for your yes.'
        case 'merge':
            return 'The autopilot goes there by itself, but asks before it merges a new version and, with stops, work that Reel did not check itself. A run you start asks before it sends and before it merges. Reel resolves a later conflict in its request without asking.'
        default:
            return 'The autopilot goes there by itself. A run you start asks before it sends.'
    }
}

/** How far a change of the project's files goes that a person was shown whole. */
export function sends(level: Level, { service, request }: ForgeWords): string {
    switch (level) {
        case 'commit':
            return 'Reel keeps the commit in a branch of your repository and sends nothing. You merge it yourself.'
        case 'branch':
            return `Reel pushes a branch to ${service} and opens no ${request}.`
        case 'pull_request':
            return `Reel opens a ${request} and leaves it for you to merge.`
        case 'merge':
            return `Reel opens a ${request} and merges it once its checks pass, also where the repository has none: you see the whole change here.`
        default:
            return 'Reel takes it as far as the level of the project says.'
    }
}

/** What Reel says of the checks that it did not run itself, "" when it ran them all. */
export function lack(own?: OwnChecks | null): string {
    if (!own) return ''
    if (!own.known) return 'Reel cannot tell whether it ran its own'
    if (!own.ran) return 'Reel ran none of its own'
    return own.without?.length ? 'Reel does not run those of ' + own.without.join(', ') : ''
}
