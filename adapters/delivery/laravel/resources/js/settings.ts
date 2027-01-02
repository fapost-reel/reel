// The settings pages: the props their handlers send, and how one setting is saved.
import { ref, watch } from 'vue'
import { useAction } from './actions'
import type { Level, Notice } from './types'

export interface Own {
    parallel: number
    checksWait: number
    account: string
    depth?: string
    access?: string
    /** Why the checks are closed whatever `access` says: in next. Empty elsewhere. */
    accessClosedBy?: string
    /** Whether the folder still has Jig in it. */
    jig?: boolean
    /** What the agent a person talks with remembers: 'one' or 'new'. */
    conversations?: string
}

export interface TeamSetting {
    key: string
    value: string
    means: string
    /** The team's file names the value; else it is the default. */
    set: boolean
    /** How it is changed here: "" for a key with a field of its own, or with none. */
    kind: '' | 'choice' | 'text' | 'list'
    /** What its field starts with, and what a choice offers. */
    now: string[]
    choices: string[]
}

/** verify.full_run: 'local' or 'ci'. */
export type FullRun = 'local' | 'ci'

export const fullRunNames: Record<FullRun, string> = { local: 'On this Mac', ci: 'In CI' }

/** The values of a choice in words, by the key and the value in the file; one without words is shown as the file has it. */
export const valueNames: Record<string, Record<string, string>> = {
    'verify.full_run': fullRunNames,
    'knowledge.require_frontmatter': { true: 'Needed', false: 'Not needed' },
}

export interface Team {
    state: 'read' | 'absent' | 'unreadable'
    reason: string
    commit: string
    /** Why the team's rules keep a run from starting or from being sent, or "". */
    holds: string
    /** Only the forge can tell whether git.base_branch holds runs back. */
    askBase: boolean
    rows: TeamSetting[]
    /** What the form starts with, and the ignored folders of packages found in the project's folder. */
    template: string
    carry: string[]
    /** Where the full set of the checks runs, the default where the file says nothing. */
    fullRun: FullRun
    found: string[]
    /** A change can be asked for; why says why not where Reel sends none. */
    editable: boolean
    why: string
}

/** Whether checks run on the project's pull requests, as far as Reel can tell. */
export interface CI {
    seen: 'runs' | 'none' | 'unknown'
    /** How many pull requests were looked at, and what kept Reel from knowing. */
    looked: number
    why: string
}

export interface CarriedPath {
    path: string
    ignored: boolean
    present: boolean
    why: string
}

/** What a change of the team's file would do, for a person to say yes to. */
export interface TeamPreview {
    old: string
    new: string
    /** There is no file yet. */
    created: boolean
    base: string
    digest: string
    /** How far a yes would take it now. */
    level: Level
    keys: string[] | null
    paths: CarriedPath[] | null
    /** Of a change that leaves the full set to CI; null for any other. */
    ci: CI | null
    /** What will not go on once the change is in the file, or "". */
    holds: string
}

export interface Previewed {
    preview: TeamPreview | null
    /** "", "branch_template", "carry", "full_run", "file", or another key by its name in the file. */
    field: string
    reason: string
}

/** The last change of the team's file that a person said yes to. */
export interface TeamChange {
    state: 'sending' | 'waiting' | 'merged' | 'opened' | 'pushed' | 'kept' | 'failed'
    underWay: boolean
    reason: string
    url: string
    number: number
    branch: string
    level: Level
    keys: string[] | null
    /** Merges a branch that stayed in the project's own repository. */
    command: string
    at: string
}

export interface Token {
    state: 'saved' | 'missing' | 'expired' | 'unreadable' | 'unknown'
    saved: string | null
    until: string | null
    reason: string
    commands: string[]
}

export interface Machine {
    parallel: number
    /** Codes of `languages`, "" where none is chosen. */
    spoken: string
    documents: string
    languages: { code: string; name: string; own: string }[]
    token: Token
    address: string
    data: string
}

/** A program Reel uses, and whether Reel's own PATH has it. */
export interface Program {
    name: 'git' | 'gh' | 'glab' | 'claude'
    found: boolean
}

/** What takes longer to tell of a program. */
export interface ProgramAnswer {
    /** As a stage finds it, "" where it said none. */
    version: string
    /** Of gh and glab: whether an account is signed in for the projects on their forge, "" where none is. */
    account: '' | 'yes' | 'no' | 'unknown'
    /** The project `account` is about, or that needs the program that is missing. */
    project: string
}

/** How starting at login stands for the Reel that shows the page. */
export interface Login {
    /** Why it cannot be told, "" when it can. */
    unknown: string
    on: boolean
    broken: boolean
    /** This Reel is the one started at login. */
    mine: boolean
    /** This Reel has builds, so it can be turned on. */
    builds: boolean
    /** The data folder it is on for, where that is another one than this Reel's. */
    folder: string
    loaded: 'yes' | 'no' | 'unknown' | ''
    pending: boolean
    missing: string[] | null
    leftOut: string[] | null
    gaveUp: boolean
    failure: { why: string; at: string } | null
    log: string
    commit: string
}

export interface Bot {
    state: 'saved' | 'missing' | 'unreadable' | 'unknown'
    saved: string | null
    reason: string
}

export interface Messages {
    /** Why this Reel sends nothing, or "". */
    reason: string
    mac: boolean
    autopilot: boolean
    manual: boolean
    chat: { id: string; name: string }
    /** The newest message of each channel when it did not certainly go out. */
    telegram: Notice | null
    desktop: Notice | null
}

interface Setting {
    path(): string
    body(value: string): Record<string, string>
    /** The name the refusal of this setting comes back under. */
    error: string
    stored(): string
}

/**
 * One setting of a form that saves each on its own: what the field holds, and why the last value
 * was refused. A value that was not taken gives way to the one that holds.
 */
export function useSetting(setting: Setting) {
    const value = ref(setting.stored())
    const said = ref('')
    const { busy, refusal, post } = useAction()
    const back = () => (value.value = setting.stored())

    watch(setting.stored, back)
    watch(refusal, (now) => now && back())

    function save() {
        said.value = ''
        if (value.value === setting.stored()) return
        post(setting.path(), setting.body(value.value), {
            onError: (errors) => (said.value = (errors[setting.error] ?? '').replace('refused: ', '')),
            onSuccess: back,
        })
    }

    return { value, busy, save, refusal: () => said.value || refusal.value }
}

/** One thing a stop would cut off; run is "" where it belongs to no run. */
export interface UnderWay {
    kind: 'run' | 'script' | 'dialog' | 'issue' | 'merge' | 'update' | 'send' | 'connect' | 'board' | 'message' | 'place' | 'leave'
    project: string
    name: string
    task: string
    run: string
    stage: string
    what: string
    since: string
}

/** Reel itself, on This Mac. */
export interface Reel {
    /** version is what the program says of itself, "0.1.0+abc1234". */
    build: { commit: string; at: string; changed: boolean; version?: string } | null
    inTheWay: UnderWay[]
    copy: { at: string; size: number } | null
    unread: string
    backups: string
    /** The stable Reel as next sees it; null or absent in stable. */
    stable?: { runs: boolean; build: string; address: string; version?: string; release?: string } | null
}
