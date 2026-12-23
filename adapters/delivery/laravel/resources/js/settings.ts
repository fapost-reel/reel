// The settings pages: the props their handlers send, and how one setting is saved.
import { ref, watch } from 'vue'
import { useAction } from './actions'

export interface Own {
    parallel: number
    checksWait: number
    account: string
}

export interface TeamSetting {
    key: string
    value: string
    means: string
    /** The team's file names the value; else it is the default. */
    set: boolean
}

export interface Team {
    state: 'read' | 'absent' | 'unreadable'
    reason: string
    commit: string
    /** Why the team's rules keep a run from starting or from being sent, or "". */
    holds: string
    /** Only GitHub can tell whether git.base_branch holds runs back. */
    askBase: boolean
    rows: TeamSetting[]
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
    token: Token
    address: string
    data: string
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
