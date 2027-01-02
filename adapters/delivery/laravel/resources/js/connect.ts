import type { Trust } from './types'
// Connecting a folder to Reel: what handlers/connect answers with, and the window that chooses a folder.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { tell } from './actions'
import type { SectionPreview, SetupPlace } from './boardSetup'
import type { Forge } from './types'

export interface Question { id: string; path: string; what: string; was: string; now: string; unknown: boolean }
export interface Commit { hash: string; title: string }

export interface Plan {
    jig: string; base: string; on: string; branch: string; digest: string
    questions: Question[]
    goes: { path: string; count: number }[]
    cleared: string[]; comes: string[]; notes: string[]; mentions: string[]; openTasks: string[]
    uncommitted: number; unpushed: Commit[]; ownHooks: boolean
    /** A folder that never had Jig: every file of the commit is given whole. */
    bare: boolean
    added: { path: string; content: string }[]; changed: { path: string; was: string; now: string }[]
    profiles: { name: string; because: string }[]; kept: string[]
    /** The shared documents the commit adds, which an agent may write. */
    blank: string[]
    /** What the chosen tracker adds; no other list of the plan names its file. noBoard is why the plan is without it. */
    board?: Pick<SectionPreview, 'old' | 'new' | 'created' | 'board'> | null
    noBoard?: string
    /** The default branch has a board already, so none is offered. */
    described?: boolean
}

export type State = 'trust' | 'plan' | 'refused' | 'waits' | 'behind' | 'old' | 'foreign' | 'pull' | 'connected'

/** What an agent proposed for a folder without Jig; a yes to a document goes by its digest. */
export interface Reading {
    commit: string; files: number; read: number; notRead: string[]; unsure: string[]
    documents: { path: string; text: string; digest: string }[]
    usd: number; priced: boolean; seconds: number; at: string
}

/** One thing that will not work in a folder, or, where unknown, that could not be learned. */
export interface Limit { what: string; why: string; way: string; unknown: boolean }

export interface Look {
    /** The person's answer about the folder; while state is "trust" nothing else is shown. */
    trust?: Trust
    address?: string | null
    forge?: Forge | null
    /** What its git shows; what the forge does not allow comes by itself. */
    limits?: Limit[] | null
    state: State
    error: string
    moved: boolean
    path: string; name: string; project: string
    add: boolean; noted: boolean; noRepository: boolean
    plan: Plan | null
    branch: { on: string; commit: string; files: number; since: string; bare?: boolean; board?: boolean } | null
    unpushed: Commit[]
    reading?: Reading | null
    barred: string
    /** What Reel made in a tracker for the folder, or asked for. */
    place?: SetupPlace | null
}

export interface Sent { error: string; url: string; accounts?: string[] | null; service: string }
export interface Request { error: string; remote: string; pull: string; url: string; noOrigin?: boolean; accounts?: string[] | null; service?: string }
export interface Row { path: string; name: string; state: string; why: string; since: string; reading: boolean; trust?: Trust }

export const connectAt = (path: string) => '/connect?path=' + encodeURIComponent(path)

/** An address the page may lead to. */
export const web = (url: string) => (/^https?:\/\//.test(url) ? url : '')

/**
 * The window that chooses a folder. The daemon opens it: a browser does not tell a page where a
 * chosen folder is.
 */
export function useFolderWindow(chosen: (path: string) => void) {
    const choosing = ref(false)
    const failed = ref('')
    // The daemon closes its window when the request goes. A browser may keep a page it left, with its
    // requests, for the way back, so leaving ends this one too.
    let asking: AbortController | undefined
    const leave = () => asking?.abort()
    onMounted(() => window.addEventListener('pagehide', leave))
    onBeforeUnmount(() => {
        window.removeEventListener('pagehide', leave)
        leave()
    })

    async function choose() {
        if (choosing.value) return
        choosing.value = true
        failed.value = ''
        const { signal } = (asking = new AbortController())
        try {
            const got = await tell<{ path: string; error: string }>('/projects/folder', signal)
            // Kept as it came: a field cannot show a line break of a folder's name, but it is sent.
            if (got.path) chosen(got.path)
            failed.value = got.error
        } catch (error) {
            if (signal.aborted) return
            failed.value = error instanceof TypeError
                ? 'Reel does not answer. Check that it runs, or type the path.'
                : 'The folder window could not be asked for. Reload the page, or type the path.'
        } finally {
            choosing.value = false
        }
    }

    return { choosing, failed, choose }
}
