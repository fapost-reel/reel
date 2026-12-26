// The change of the team's file: the edits that are not sent, what they would do, and the yes.
import { computed, ref, watch } from 'vue'
import { ask, useAction } from './actions'
import type { FullRun, Previewed, Team, TeamPreview } from './settings'

/** What is sent. fullRun is '' unless it was changed: the checkout may be behind the file, which keeps its own then. */
type Sent = Omit<Values, 'fullRun'> & { fullRun: FullRun | '' }

interface Values {
    template: string
    carry: string[]
    fullRun: FullRun
}

// No template is the default one.
const named = (template: string) => template.trim() || 'task/{id}'
const same = (a: Values, b: Values) => named(a.template) === named(b.template) && a.fullRun === b.fullRun && a.carry.length === b.carry.length && a.carry.every((p, i) => p === b.carry[i])
const of = (team: Team): Values => ({ template: team.template ?? '', carry: [...(team.carry ?? [])], fullRun: team.fullRun ?? 'local' })

export function useTeamForm(address: () => string, team: () => Team) {
    const template = ref(of(team()).template)
    const carry = ref(of(team()).carry)
    const fullRun = ref(of(team()).fullRun)
    /** A path that is typed and not yet added. */
    const typed = ref('')
    const values = (): Values => ({ template: template.value, carry: carry.value, fullRun: fullRun.value })

    // Kept here: the next live refresh brings the page's errors anew, without these.
    const errors = ref({ branch_template: '', carry: '', general: '', changed: '' })
    const clear = () => (errors.value = { branch_template: '', carry: '', general: '', changed: '' })

    /** What is shown, and the values it was worked out from. */
    const shown = ref<{ preview: TeamPreview; values: Sent } | null>(null)
    const loading = ref(false)
    const failed = ref('')
    /** The form stands aside while the change is read and shown. */
    const open = computed(() => loading.value || !!shown.value || !!failed.value)
    let asked = 0

    // A newer file takes the form along, but never over an edit that was not sent.
    watch(team, (now, was) => {
        const edited = !same(values(), of(was))
        // Taken over beside another edit too: left behind, the old value would be sent as a choice.
        if (fullRun.value === of(was).fullRun) fullRun.value = of(now).fullRun
        // What was sent stays until the file holds it, so that a change that failed can be tried again.
        if (edited) return
        template.value = of(now).template
        carry.value = of(now).carry
    })

    const dirty = computed(() => !same(values(), of(team())) || !!typed.value.trim())

    function add(path: string) {
        // The file lists a folder without the slash a person may type after it.
        const clean = path.trim().replace(/\/+$/, '')
        if (clean && !carry.value.includes(clean)) carry.value = [...carry.value, clean]
        errors.value.carry = ''
    }
    function addTyped() {
        add(typed.value)
        typed.value = ''
    }
    function remove(path: string) {
        carry.value = carry.value.filter((p) => p !== path)
        errors.value.carry = ''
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
        const from: Sent = { template: template.value.trim(), carry: [...carry.value], fullRun: fullRun.value === of(team()).fullRun ? '' : fullRun.value }
        const changed = errors.value.changed
        clear()
        errors.value.changed = changed
        shown.value = null
        failed.value = ''
        loading.value = true
        const query = new URLSearchParams({ branch_template: from.template, full_run: from.fullRun })
        for (const path of from.carry) query.append('carry', path)
        let got: Previewed
        try {
            got = await ask<Previewed>(address() + '/settings/team/preview?' + query)
        } catch {
            got = { preview: null, field: '', reason: 'The change could not be read. Check that Reel runs, then try again.' }
        }
        if (mine !== asked) return
        loading.value = false
        if (got.preview) shown.value = { preview: got.preview, values: from }
        else if (got.field === 'branch_template' || got.field === 'carry') errors.value[got.field] = got.reason
        else failed.value = got.reason || 'The change could not be read.'
    }

    const { busy, refusal, post } = useAction()

    function send() {
        if (!shown.value) return
        const { preview, values: from } = shown.value
        clear()
        post(
            address() + '/settings/team',
            { branch_template: from.template, carry: from.carry, full_run: from.fullRun, base: preview.base, digest: preview.digest },
            {
                onSuccess: back,
                onError: (refused) => {
                    // Said here, at its place, and not as one general refusal.
                    refusal.value = ''
                    if (refused.changed) {
                        errors.value.changed = refused.changed
                        void show()
                    } else if (refused.branch_template || refused.carry) {
                        back()
                        errors.value.branch_template = refused.branch_template ?? ''
                        errors.value.carry = refused.carry ?? ''
                    } else errors.value.general = refused.team ?? refused.file ?? refused.full_run ?? 'Nothing was sent.'
                },
            },
        )
    }

    return { template, carry, fullRun, typed, errors, shown, loading, failed, open, dirty, busy, refusal, add, addTyped, remove, show, back, send }
}
