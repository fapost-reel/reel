import type { Level } from './types'

/** The levels as a person is shown them, in the order they are offered. */
export const levels: { level: Level; name: string }[] = [
    { level: 'ask', name: 'Show me first' },
    { level: 'commit', name: 'Commit' },
    { level: 'branch', name: 'Branch' },
    { level: 'pull_request', name: 'Pull request' },
    { level: 'merge', name: 'Merge' },
]
