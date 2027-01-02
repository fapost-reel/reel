// The state of Reel's builds: asked from the daemon, since a switch writes no event of a journal.
import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { ask, tell } from './actions'

export interface Switching {
    /** False where Reel was started by itself, with no builds to switch between. */
    managed: boolean
    phase: '' | 'trying' | 'waiting' | 'stopping'
    target: string
    /** The build that runs. */
    current: string
    /** The runs a waiting switch waits for, and whether anything else is under way. */
    waitsFor: { project: string; run: string; task: string }[] | null
    /** Something is under way that a switch would cut off. */
    busy: boolean
    problem: string
    /** The release with the highest number past the current build. */
    offer: { commit: string; at: string; missing: string[]; version: string; news: Section[] } | null
    previous: { commit: string; why: string } | null
    /** With fell Reel went back from it by itself, after it fell over or did not start twice. */
    failed: { commit: string; why: string; at: string; fell: boolean } | null
    /** The release number of each build that is one, by its commit. */
    versions: Record<string, string> | null
    /** What the release that runs says of itself. */
    news: Section[] | null
    /** The newest build of main where stable does not take it. */
    unreleased: { commit: string; at: string } | null
    /** This Mac follows main and a build of it runs, so no release is offered. */
    onMain: boolean
    /** The newest build of main made to follow the one that runs. */
    main: { commit: string; at: string; missing: string[]; untested: boolean; unfit: string } | null
    /** What a person types on the Mac to go back to the release left for main, also when Reel does not come up. */
    goBack: string
    /** What a person types to go back to the build before, where no page opens. */
    back: string
    /** What starts the builds is too old to go back by itself in every case where a newer one does. */
    oldParent: boolean
}

/** What the change log says of one release. */
export interface Section {
    version: string
    text: string
}

/** How a commit is said to a person. */
export const short = (commit: string) => commit.slice(0, 7)

/** How a build is named: by its release number, else by its commit. */
export const called = (commit: string, versions?: Record<string, string> | null) => versions?.[commit] ?? short(commit)

/** How often the state is asked, while a switch is under way and otherwise. */
export const busyPoll = 1000
export const idlePoll = 5000

export const switching = shallowRef<Switching | null>(null)

let users = 0
let timer: ReturnType<typeof setTimeout> | undefined

async function poll() {
    clearTimeout(timer)
    try {
        switching.value = await ask<Switching>('/reel')
    } catch {
        // A daemon that is gone, as in the moment of a switch: what was said stays.
    }
    clearTimeout(timer)
    // A Reel with no builds stays one for as long as it runs.
    if (users > 0 && switching.value?.managed !== false) timer = setTimeout(poll, switching.value?.phase ? busyPoll : idlePoll)
}

/** Keeps the state current while the component that asks is on the page. */
export function useSwitching() {
    const busy = ref(false)
    const refusal = ref('')

    onMounted(() => {
        // Only a Reel that was started by a parent says that there are builds to ask about.
        if (users++ === 0 && document.querySelector('meta[name="reel-builds"]')) void poll()
    })
    onBeforeUnmount(() => {
        if (--users === 0) clearTimeout(timer)
    })

    /** A press. What it is refused for stands until the next one. */
    async function press(path: string, body: Record<string, unknown> = {}) {
        if (busy.value) return
        busy.value = true
        refusal.value = ''
        try {
            refusal.value = (await tell<{ message: string }>(path, AbortSignal.timeout(60_000), body)).message
        } catch {
            refusal.value = 'Reel does not answer; nothing is known to have changed.'
        }
        await poll()
        busy.value = false
    }

    return { switching, busy, refusal, press }
}
