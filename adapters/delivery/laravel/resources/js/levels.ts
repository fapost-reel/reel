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
            return 'The autopilot goes there by itself, but asks before it merges a new version or work that Reel did not check itself. A run you start asks before it sends and before it merges.'
        default:
            return 'The autopilot goes there by itself. A run you start asks before it sends.'
    }
}

/** What Reel says of the checks that it did not run itself, "" when it ran them all. */
export function lack(own?: OwnChecks | null): string {
    if (!own) return ''
    if (!own.known) return 'Reel cannot tell whether it ran its own'
    if (!own.ran) return 'Reel ran none of its own'
    return own.without?.length ? 'Reel does not run those of ' + own.without.join(', ') : ''
}
