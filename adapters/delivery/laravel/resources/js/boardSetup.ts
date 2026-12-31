// What the page asks and is told while a person sets a board up.
import { ref } from 'vue'
import type { Board, BoardMove, KeptTracker } from './board'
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
    /** The trackers there are for the repository. */
    trackers: TrackerWords[]
    /** The logins to choose from before the setup of a folder begins, of the forge called service. */
    accounts?: string[]
    service?: string
}

/** A kind of tracker with the words the page says of it. */
export interface TrackerWords {
    kind: string
    title: string
    name: string
    /** The one address there is, "" where a person types their own, such as example. */
    address: string
    example: string
    /** What holds the token, "" for one a person types, which needs the rights. */
    program: string
    rights: string
    /** An example of the short id of a project, which the numbers of its issues begin with, "" where it has none. */
    short: string
    /** The regular expression one to be made has to match, and the same in words. */
    shortForm: string
    shortSays: string
    /** What a new project can be made by, and what each brings. */
    templates: { value: string; name: string }[]
    templated: string
    /** What a card stands in there, as project or board, and what is said where the list of them is empty. */
    noun: string
    none: string
    /** Ends "a new project Bookshelf", with {host} for that of the address, "" where Reel makes none. */
    where: string
    /** Where a person makes one or changes its columns, "" where the page has no such address. */
    site: string
    /** How issues get their cards, "" where each has one. */
    issues: string
    /** Why no column can be chosen where a project has no fit field. */
    fieldless: string
    /** What the columns are, with {field} for the name of the field. */
    columns: string
    /** What a move does besides moving the card, "" for nothing. */
    effect: string
}

/** A project of the tracker that Reel made, or asked for and does not know the end of. */
export interface SetupPlace {
    state: 'asked' | 'made'
    kind: string
    /** What a person knows it by, and what their word on it goes back with. */
    named: string
    page: string
    /** Whose it is, "" where the tracker has no such thing. */
    owner: string
    address: string
    id: string
    name: string
    short: string
    login: string
}
/** The project as a person reads it, with its short id where it has one, and where it is. */
export const called = (p: { name: string; short: string }) => p.name + (p.short && ` (${p.short})`)
export const stands = (p: SetupPlace) => p.page || p.address + (p.owner && ' for ' + p.owner)

export interface ListedPlace {
    id: string
    name: string
    short: string
    page: string
}

export interface PlaceEnd {
    place: SetupPlace | null
    /** One of that id and name is there, and the person says whether it is theirs. */
    unnamed: boolean
    why: string
    error: string
}

export interface StateField {
    /** The ids are "" where the tracker goes by the names. */
    id: string
    name: string
    columns: { id: string; name: string; resolved: boolean }[]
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

/** What a person chose for the cards of a folder. The page alone holds it until the commit. */
export interface ChosenBoard {
    kind: string
    address: string
    place: string
    page: string
    field: string
    columns: string[]
    /** Those of the columns, by their names, where the tracker gives any. */
    ids: Record<string, string>
    policy: string
    moves: BoardMove[]
    /** What the numbers of its issues begin with, "" for numbers alone. */
    short: string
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
