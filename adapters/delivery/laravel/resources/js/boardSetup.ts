// What the page asks and is told while a person sets a board up.
import { ref } from 'vue'
import type { Board, KeptTracker } from './board'
import type { Level } from './types'

/** What a setup begins with. */
export interface SetupStart {
    /** Why no section can be sent from here, "" when one can. */
    reason: string
    /** The file alone is why: the steps still make a section, for the person to put there. */
    byHand: boolean
    /** The external stages of the project's process. */
    stages: string[]
    level: Level
    place: SetupPlace | null
    kept: KeptTracker[]
}

/** A project of the tracker that Reel made, or asked for and does not know the end of. */
export interface SetupPlace {
    state: 'asked' | 'made'
    address: string
    id: string
    name: string
    short: string
    login: string
}

export interface ListedPlace {
    id: string
    name: string
    short: string
}

export interface PlaceEnd {
    place: SetupPlace | null
    /** One of that id and name is there, and the person says whether it is theirs. */
    unnamed: boolean
    why: string
    error: string
}

export interface StateField {
    name: string
    columns: { name: string; resolved: boolean }[]
    /** The values Reel cannot name a column by. */
    unfit: string[]
}

export interface SectionPreview {
    old: string
    new: string
    created: boolean
    digest: string
    level: Level
    board: Board
}

/** One step of a setup: it is asked for once at a time, and an answer that a newer question overtook is dropped. */
export function useStep(silent = 'Reel does not answer. Check that it runs, then try again.') {
    const busy = ref(false)
    const failed = ref('')
    let asked = 0

    async function step<T extends { error: string }>(request: Promise<T>): Promise<T | null> {
        const mine = ++asked
        busy.value = true
        failed.value = ''
        let got: T | null = null
        try {
            got = await request
        } catch {
            // Said below.
        }
        if (mine !== asked) return null
        busy.value = false
        failed.value = got ? got.error : silent
        return got
    }
    function drop() {
        asked++
        busy.value = false
        failed.value = ''
    }
    return { busy, failed, step, drop }
}
