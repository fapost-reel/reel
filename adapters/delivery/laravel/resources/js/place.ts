/** Where a project's checks run, as Reel found it. Paths of the home folder begin with "~". */
export interface Place {
    choice: '' | 'container' | 'mac'
    /** What was found: nothing, a container Reel runs checks in, one it cannot yet, or a Docker that says nothing. */
    found: 'none' | 'container' | 'other' | 'silent'
    /** Why the project is taken to live in a container that Reel cannot run checks in yet. */
    signs: string
    error: string
    container: PlaceContainer | null
    /** The folder of this Mac that holds the projects the container sees. */
    shared: string
    /** Where the trees of the runs go while the checks run in the container. */
    trees: string
    allowedAt: string | null
    /** The container is not the one that was allowed. */
    changed: boolean
    /** Devilbox shared the project's folder before: without a choice no check of it runs on this Mac. */
    known: boolean
    /** Why this Reel runs no check in a container, "" where a person may allow one. */
    closed: string
    /** Files that changed during a check, which hold git off the project until a person has looked. */
    tampered: string[]
}

export interface PlaceContainer {
    name: string
    user: string
    folder: string
    running: boolean
    socket: boolean
    /** The command that starts it. */
    start: string
    /** What a yes is given to: another one by then is refused. */
    digest: string
    mounts: { source: string; target: string; write: boolean; new: boolean }[]
}
