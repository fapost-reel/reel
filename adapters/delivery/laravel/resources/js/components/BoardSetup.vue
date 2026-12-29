<script setup lang="ts">
/** A board of YouTrack set up in steps: each opens once the one before it is answered, and any may be changed. */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, tell, useAction } from '../actions'
import { policies, teamSees, when, type BoardMove } from '../board'
import { useStep, type ChosenBoard, type ListedPlace, type SectionPreview, type SetupPlace, type SetupStart, type StateField } from '../boardSetup'
import { choicesOf } from '../choice'
import { useForge } from '../forge'
import { savedOn } from '../format'
import { sends } from '../levels'
import BoardPlace from './BoardPlace.vue'
import BoardText from './BoardText.vue'
import ChooseAccount from './ChooseAccount.vue'
import Dropdown from './Dropdown.vue'
import SettingRow from './SettingRow.vue'
import TeamDiff from './TeamDiff.vue'

const props = defineProps<{
    /** Of a project, which sends the section itself. */
    address?: string
    /** The folder whose connection takes the section. */
    folder?: string
}>()
/** Who the forge of a folder is asked as. */
const account = ref('')
const emit = defineEmits<{ sent: []; close: []; put: [board: ChosenBoard]; barred: [reason: string] }>()
const at = props.folder ? '/connect/board' : props.address + '/settings/board/setup'
function to(step: string, query: Record<string, string> = {}) {
    const all = new URLSearchParams({ ...query, ...(props.folder && { path: props.folder }), ...(account.value && { account: account.value }) }).toString()
    return at + step + (all && '?' + all)
}
const forge = useForge()
const gone = new AbortController()
onBeforeUnmount(() => gone.abort())

const start = ref<SetupStart | null>(null)
const unread = ref('')
async function begin() {
    try {
        const got = await ask<SetupStart>(to(''))
        if (got.reason && props.folder) return void emit('barred', got.reason)
        // The address a person typed for a project that Reel asked for or made, never one of the project's file.
        if (!start.value) typed.value = got.place?.address ?? ''
        start.value = got
        unread.value = ''
    } catch {
        unread.value = 'Reel does not answer. Reload the page to try again.'
    }
}
onMounted(begin)
const which = computed(() => start.value?.accounts ?? [])
const steps = computed(() => !!start.value && !which.value.length && (!start.value.reason || start.value.byHand))

// The address and the token.
const typed = ref('')
const tracker = computed(() => typed.value.trim().replace(/\/+$/, ''))
const kept = computed(() => start.value?.kept.find((k) => k.address === tracker.value) ?? null)
const token = ref('')
const replacing = ref(false)
const refused = ref('')
const saving = useAction()
watch(tracker, () => ((replacing.value = false), (refused.value = '')))
function save() {
    // What was typed leaves the page with the request and is kept nowhere.
    const password = token.value
    token.value = ''
    refused.value = ''
    saving.post(to('/token'), { address: tracker.value, password }, {
        onError: (errors) => (refused.value = errors.tracker_token ?? ''),
        onSuccess: () => ((replacing.value = false), void begin()),
    })
}

const ended = (how: SetupPlace | null) => start.value && (start.value.place = how)

// The columns, and what leads to them.
const place = ref<ListedPlace | null>(null)
const fields = ref<StateField[]>([])
const field = ref('')
const columns = ref<string[]>([])
const leads = ref<Record<string, string>>({})
const policy = ref('forward')
const reading = useStep()
const values = computed(() => fields.value.find((f) => f.name === field.value)?.columns ?? [])
const known = computed(() => values.value.map((c) => c.name))
const left = computed(() => known.value.filter((c) => !columns.value.includes(c)))
const events = computed<BoardMove[]>(() => {
    const of = (event: string, stage = '') => ({ event, stage, column: leads.value[event + ' ' + stage] ?? '' })
    return [of('started'), of('opened'), ...(start.value?.stages ?? []).flatMap((s) => [of('waiting', s), of('ended', s)]), of('merged')]
})
watch(tracker, () => (place.value = null))
watch(() => place.value?.id, readFields)
async function readFields() {
    fields.value = []
    field.value = ''
    reading.drop()
    if (!place.value) return
    const got = await reading.step(ask<{ fields: StateField[]; error: string }>(to('/fields', { address: tracker.value, place: place.value.id })))
    if (!got || got.error) return
    fields.value = got.fields
    if (got.fields.length === 1) field.value = got.fields[0].name
}
watch(field, () => {
    // Among those that close an issue are Duplicate and Won't fix: as columns, Reel would lead on a card the team has closed.
    columns.value = values.value.filter((c) => !c.resolved).map((c) => c.name)
    leads.value = {}
})
function lead(event: BoardMove, column: string) {
    leads.value = { ...leads.value, [event.event + ' ' + event.stage]: column }
    if (column && !columns.value.includes(column)) columns.value = [...columns.value, column]
}
function remove(column: string) {
    columns.value = columns.value.filter((c) => c !== column)
    leads.value = Object.fromEntries(Object.entries(leads.value).filter(([, to]) => to !== column))
}
const unfit = computed(() => fields.value.find((f) => f.name === field.value)?.unfit ?? [])

const draft = computed(() => ({
    address: tracker.value, field: field.value, columns: columns.value, policy: policy.value, moves: events.value.filter((e) => e.column),
}))
const ready = computed(() => !!field.value && draft.value.moves.length > 0)

// What would be sent. Another choice puts it away: a yes is to what is shown.
const preview = ref<SectionPreview | null>(null)
const section = ref('')
const looking = useStep()
const changed = ref('')
const panel = ref<HTMLElement>()
function away() {
    looking.drop()
    trying.drop()
    preview.value = null
    section.value = tried.value = changed.value = said.value = ''
}
watch(draft, away)
async function show() {
    preview.value = null
    section.value = said.value = ''
    const got = await looking.step(tell<{ preview: SectionPreview | null; section: string; error: string }>(to('/preview'), gone.signal, draft.value))
    if (!got) return
    preview.value = got.preview
    section.value = got.section
    await nextTick()
    panel.value?.focus()
}

const issue = ref('')
const tried = ref('')
const trying = useStep()
watch(place, (now) => (issue.value = now ? now.short + '-1' : ''))
async function tryIt() {
    const number = issue.value.trim()
    tried.value = ''
    const got = await trying.step(tell<{ column: string; error: string }>(to('/try'), gone.signal, { ...draft.value, issue: number }))
    if (got && !got.error) tried.value = `${number} is in ${got.column}`
}

const { busy, refusal, post } = useAction()
const said = ref('')
function send() {
    said.value = changed.value = ''
    post(at, { ...draft.value, digest: preview.value!.digest }, {
        onSuccess: () => emit('sent'),
        onError: (errors) => {
            // Said here, at its place, and not as one general refusal.
            refusal.value = ''
            if (errors.changed) {
                changed.value = errors.changed + ' This is what would be sent now.'
                void show()
            } else said.value = errors.board ?? 'Nothing was sent.'
        },
    })
}
</script>

<!-- The names are the tracker's: interpolated only, never markup. -->
<template>
    <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
    <p v-else-if="!start" class="c2" role="status">Looking whether a board can be set up here. Reel asks git and {{ forge.service }}, which may take a while.</p>
    <p v-if="start?.reason" class="tone-fail" role="alert">{{ start.reason }}</p>
    <p v-if="start?.byHand" class="c2">The steps below still make the section, for you to put into the file. No project can be created from here until then.</p>
    <template v-if="which.length">
        <p class="c2">Choose the {{ start!.service }} account.</p>
        <ChooseAccount :logins="which" :busy="false" @choose="(account = $event), (start = null), begin()" />
    </template>
    <table v-if="steps && start" class="set-table board-setup">
        <tbody>
            <SettingRow name="Your YouTrack" field="board-address">
                <input id="board-address" v-model="typed" type="text" inputmode="url" class="field" placeholder="https://team.youtrack.cloud" autocomplete="off" spellcheck="false" />
                <template #means>The address you open it at, as far as its first page.</template>
            </SettingRow>
            <SettingRow v-if="tracker" name="Your token" field="board-token" :refusal="refused || saving.refusal.value">
                <template v-if="kept && !replacing">
                    <template v-if="kept.state === 'saved'">Saved {{ savedOn(kept.saved!) }}<template v-if="kept.as">, as {{ kept.as }}</template></template>
                    <p v-else-if="kept.reason" class="tone-fail" role="alert">{{ kept.reason }}</p>
                    <span class="line"><button type="button" class="btn" @click="replacing = true">Replace</button></span>
                </template>
                <form v-else class="line" @submit.prevent="save">
                    <input id="board-token" v-model="token" type="password" class="field" placeholder="Token" autocomplete="off" />
                    <button type="submit" class="btn" :class="{ primary: !field }" :disabled="saving.busy.value || token === ''">Save</button>
                    <button v-if="replacing" type="button" class="btn" @click="(replacing = false), (token = '')">Keep the old one</button>
                </form>
                <template #means>
                    <template v-if="kept && !replacing">A token for this address is saved<template v-if="kept.as">, as {{ kept.as }}</template>.</template>
                    <template v-else>Your token goes to this address and is kept in the Keychain. It needs the scope YouTrack, and YouTrack Administration to create a project. It may do more than Reel does with it: give it no other scope.</template>
                    <span v-if="kept?.projects.length"> There is one token for each address, so another one serves these projects too: {{ kept.projects.join(', ') }}.</span>
                </template>
            </SettingRow>
            <BoardPlace v-if="kept" :key="tracker + kept.saved" v-model="place" :to="to" :tracker="tracker" :made="start.place" :ended="ended" :creates="!start.byHand" />
            <SettingRow v-if="place && (reading.busy.value || reading.failed.value || fields.length !== 1)" name="Field of the column" field="board-field" :refusal="reading.failed.value">
                <p v-if="reading.busy.value" class="c2" role="status">Reading the columns</p>
                <button v-else-if="reading.failed.value" type="button" class="btn" @click="readFields">Try again</button>
                <p v-else-if="!fields.length">None: the issues of this project have no state, so Reel cannot move them.</p>
                <Dropdown v-else id="board-field" v-model="field" :options="fields.map((f) => ({ value: f.name, name: f.name, note: f.columns.map((c) => c.name).join(', ') }))" placeholder="Choose a field" />
                <template #means>The field of an issue whose value is the column of its card.</template>
            </SettingRow>
            <template v-if="field">
                <SettingRow name="Columns, in their order">
                    <ol class="set-paths">
                        <li v-for="c in columns" :key="c">
                            <span>{{ c }}</span>
                            <button type="button" class="btn ghost small" :aria-label="'Remove ' + c" @click="remove(c)">Remove</button>
                        </li>
                    </ol>
                    <p v-if="!columns.length" class="c3">none</p>
                    <span v-if="left.length" class="set-found">
                        <button v-for="c in left" :key="c" type="button" class="btn small" @click="columns = [...columns, c]">Add {{ c }}</button>
                    </span>
                    <template #means>
                        The values of {{ field }} in the order your cards go through them, at first without those that close an issue. Take out what is no step of the way. One that you add, or lead an event to, stands last.
                        <span v-if="unfit.length">Reel cannot name these in a section, so it leaves their cards alone: {{ unfit.join(', ') }}.</span>
                    </template>
                </SettingRow>
                <SettingRow v-for="(e, i) in events" :key="e.event + e.stage" :name="when(e, forge.request)" :field="'board-event-' + i">
                    <Dropdown
                        :id="'board-event-' + i"
                        :model-value="e.column"
                        :options="[{ value: '', name: 'No move' }, ...known.map((c) => ({ value: c, name: c }))]"
                        @update:model-value="lead(e, $event)"
                    />
                    <template v-if="i === 0" #means>The column each event of a run leads its card to.</template>
                </SettingRow>
                <SettingRow name="Policy" field="board-policy">
                    <Dropdown id="board-policy" v-model="policy" :options="choicesOf({ forward: 'Forward only', ask: 'Ask before a move back', free: 'Forward and back' })" />
                    <template #means>{{ policies[policy] }}</template>
                </SettingRow>
            </template>
        </tbody>
    </table>
    <div v-if="(steps || folder) && !preview" class="set-actions">
        <button v-if="field" type="button" class="btn primary" :disabled="!ready || looking.busy.value" @click="show">{{ folder ? 'Show the section' : 'Show what is sent' }}</button>
        <button type="button" class="btn" @click="emit('close')">Leave the setup</button>
        <span v-if="field && !ready" class="c3">Lead at least one event to a column.</span>
    </div>
    <p v-if="looking.busy.value" class="c2" role="status">Reading what would change. Reel asks git and {{ forge.service }}, which may take a while.</p>
    <p v-if="looking.failed.value" class="tone-fail" role="alert">{{ looking.failed.value }}</p>
    <template v-if="section">
        <p>Put this at the end of <code>.reel/process.yaml</code> on the default branch, then allow it here:</p>
        <pre class="script-text"><code>{{ section }}</code></pre>
    </template>
    <div v-if="preview" ref="panel" class="set-preview" tabindex="-1" role="group" :aria-label="folder ? 'The section' : 'What is sent'">
        <p v-if="changed" class="tone-fail" role="alert">{{ changed }}</p>
        <p><template v-if="preview.created">This makes</template><template v-else>This changes</template> <code>.reel/process.yaml</code>:</p>
        <TeamDiff :old="preview.old" :new="preview.new" />
        <p v-if="!folder">{{ sends(preview.level, forge) }}</p>
        <BoardText :board="preview.board" />
        <form class="set-add" @submit.prevent="tryIt">
            <input v-model="issue" type="text" class="field mono" aria-label="Number of an issue" autocomplete="off" spellcheck="false" />
            <button type="submit" class="btn" :disabled="!issue.trim() || trying.busy.value">Try it on an issue</button>
        </form>
        <p v-if="trying.busy.value" class="c2" role="status">Reading the card</p>
        <p v-else-if="trying.failed.value" class="tone-fail" role="alert">{{ trying.failed.value }}</p>
        <p v-else-if="tried" role="status">{{ tried }}</p>
        <p v-else class="c2">Reel reads where its card is, as it would from then on, and moves nothing.</p>
        <p v-if="folder" class="script-warning">It goes into the commit of the connection. No card moves until you allow it in the project’s settings after the merge.</p>
        <p v-else class="script-warning">
            {{ teamSees(true) }} What happens in a run from this press on moves its card once this text is on the default branch, and nothing moves before.
        </p>
        <p v-if="said || refusal" class="tone-fail" role="alert">{{ said || refusal }}</p>
        <div class="set-actions">
            <button v-if="folder" type="button" class="btn primary" @click="emit('put', { ...draft, short: place!.short })">Put it into the connection</button>
            <button v-else type="button" class="btn primary" :disabled="busy" @click="send">{{ busy ? 'Sending' : 'Send and allow' }}</button>
            <button type="button" class="btn" @click="emit('close')">Leave the setup</button>
        </div>
    </div>
</template>
