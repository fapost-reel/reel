// The change of the team's file: the edits that are not sent, what they would do, and the yes.
import { computed, ref, watch } from 'vue'
import { ask, useAction } from './actions'
import type { FullRun, Previewed, Team, TeamPreview } from './settings'

/** What is sent: a value that was not changed is '' or null, and a key left out. The checkout may be behind the file, which keeps its own then. */
type Sent = Omit<Values, 'fullRun' | 'carry'> & { fullRun: FullRun | ''; carry: string[] | null }

interface Values {
    template: string
    carry: string[]
    fullRun: FullRun
    /** The keys that are changed by their name in the file: a list, or one value alone in one. */
    keys: Record<string, string[]>
}

// No template is the default one.
const named = (template: string) => template.trim() || 'task/{id}'
const equal = (a: string[], b: string[] = []) => a.length === b.length && a.every((v, i) => v.trim() === b[i])
/** The keys of a that are others in b. */
const changed = (a: Values, b: Values) => Object.fromEntries(Object.entries(a.keys).filter(([key, now]) => !equal(now, b.keys[key])).map(([key, now]) => [key, now.map((v) => v.trim())]))
const same = (a: Values, b: Values) => named(a.template) === named(b.template) && a.fullRun === b.fullRun && equal(a.carry, b.carry) && !Object.keys(changed(a, b)).length
const of = (team: Team): Values => ({
    template: team.template ?? '', carry: [...(team.carry ?? [])], fullRun: team.fullRun ?? 'local',
    keys: Object.fromEntries((team.rows ?? []).filter((row) => row.kind).map((row) => [row.key, [...row.now]])),
})

/** The list with one path more, as the file names it: without the slash a person may type after a folder. */
export function withPath(paths: string[], path: string): string[] {
    const clean = path.trim().replace(/\/+$/, '')
    return clean && !paths.includes(clean) ? [...paths, clean] : paths
}

export function useTeamForm(address: () => string, team: () => Team) {
    const template = ref(of(team()).template)
    const carry = ref(of(team()).carry)
    const fullRun = ref(of(team()).fullRun)
    const keys = ref(of(team()).keys)
    /** The paths that are typed and not yet added, by the key of their list. */
    const typed = ref<Record<string, string>>({})
    const values = (): Values => ({ template: template.value, carry: carry.value, fullRun: fullRun.value, keys: keys.value })

    // Kept here: the next live refresh brings the page's errors anew, without these. By the field, beside "general" and "changed".
    const errors = ref<Record<string, string>>({})
    const clear = () => (errors.value = {})
    const placed = (field: string) => field === 'branch_template' || field === 'carry' || field in keys.value

    /** What is shown, and the values it was worked out from. */
    const shown = ref<{ preview: TeamPreview; values: Sent } | null>(null)
    const loading = ref(false)
    const failed = ref('')
    /** The form stands aside while the change is read and shown. */
    const open = computed(() => loading.value || !!shown.value || !!failed.value)
    let asked = 0

    /** The values of the last file that could be read, which an edit is told by: one that cannot be read for a moment names none. */
    const taken = ref(of(team()))
    // A newer file takes the form along, each value on its own: one left behind beside an edit of another would be sent
    // as a choice. An edit that was not sent stays, and what was sent until the file holds it, so that a change that
    // failed can be tried again.
    watch(team, (now) => {
        if (now.state === 'unreadable') return
        const was = taken.value
        const fresh = of(now)
        if (named(template.value) === named(was.template)) template.value = fresh.template
        if (equal(carry.value, was.carry)) carry.value = [...fresh.carry]
        if (fullRun.value === was.fullRun) fullRun.value = fresh.fullRun
        for (const [key, value] of Object.entries(fresh.keys)) if (equal(keys.value[key] ?? [], was.keys[key])) keys.value[key] = [...value]
        taken.value = fresh
    })

    const dirty = computed(() => !same(values(), taken.value) || Object.values(typed.value).some((path) => path.trim()))

    function addTyped() {
        for (const [key, path] of Object.entries(typed.value)) {
            if (key === 'worktree.carry') carry.value = withPath(carry.value, path)
            else keys.value[key] = withPath(keys.value[key] ?? [], path)
        }
        typed.value = {}
    }

    function back() {
        asked++
        shown.value = null
        loading.value = false
        failed.value = ''
        clear()
    }

    // Reel asks git and the forge for it, which takes seconds. An answer that comes late is dropped.
    async function show() {
        addTyped()
        const mine = ++asked
        const was = taken.value
        const from: Sent = {
            template: named(template.value) === named(was.template) ? '' : named(template.value),
            carry: equal(carry.value, was.carry) ? null : [...carry.value],
            fullRun: fullRun.value === was.fullRun ? '' : fullRun.value,
            keys: changed(values(), was),
        }
        const moved = errors.value.changed ?? ''
        clear()
        errors.value.changed = moved
        shown.value = null
        failed.value = ''
        loading.value = true
        const query = new URLSearchParams({ branch_template: from.template, full_run: from.fullRun })
        // A list that was emptied is one empty path: none at all is a list left alone.
        for (const path of from.carry?.length === 0 ? [''] : (from.carry ?? [])) query.append('carry', path)
        for (const [key, now] of Object.entries(from.keys)) {
            // Named apart from its values: a list that was emptied has none.
            query.append('key', key)
            for (const value of now) query.append(key, value)
        }
        let got: Previewed
        try {
            got = await ask<Previewed>(address() + '/settings/team/preview?' + query)
        } catch {
            got = { preview: null, field: '', reason: 'The change could not be read. Check that Reel runs, then try again.' }
        }
        if (mine !== asked) return
        loading.value = false
        if (got.preview) shown.value = { preview: got.preview, values: from }
        else if (placed(got.field)) errors.value[got.field] = got.reason
        else failed.value = got.reason || 'The change could not be read.'
    }

    const { busy, refusal, post } = useAction()

    function send() {
        if (!shown.value) return
        const { preview, values: from } = shown.value
        clear()
        post(
            address() + '/settings/team',
            { branch_template: from.template, carry: from.carry, full_run: from.fullRun, keys: from.keys, base: preview.base, digest: preview.digest },
            {
                onSuccess: back,
                onError: (refused) => {
                    // Said here, at its place, and not as one general refusal.
                    refusal.value = ''
                    if (refused.changed) {
                        errors.value.changed = refused.changed
                        void show()
                    } else if (Object.keys(refused).some(placed)) {
                        back()
                        errors.value = { ...refused }
                    } else errors.value.general = refused.team ?? refused.file ?? refused.full_run ?? 'Nothing was sent.'
                },
            },
        )
    }

    return { template, carry, fullRun, keys, typed, errors, shown, loading, failed, open, dirty, busy, refusal, show, back, send }
}
