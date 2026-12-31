<script setup lang="ts">
/** The board of a tracker set up in steps: each opens once the one before it is answered, and any may be changed. */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ask, tell, useAction } from '../actions'
import { policies, teamSees, when, type BoardMove } from '../board'
import { useStep, type ChosenBoard, type ListedPlace, type PlaceEnd, type SectionPreview, type SetupStart, type StateField } from '../boardSetup'
import { choicesOf } from '../choice'
import { useForge } from '../forge'
import { savedOn } from '../format'
import { sends } from '../levels'
import BoardAsked from './BoardAsked.vue'
import BoardGiven from './BoardGiven.vue'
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
/** Which of the trackers is set up, "" until one is chosen. */
const kind = ref('')
const emit = defineEmits<{ sent: []; close: []; put: [board: ChosenBoard]; barred: [reason: string] }>()
const at = props.folder ? '/connect/board' : props.address + '/settings/board/setup'
function to(step: string, query: Record<string, string> = {}) {
    const all = new URLSearchParams({ ...query, ...(props.folder && { path: props.folder }), ...(account.value && { account: account.value }), ...(kind.value && { kind: kind.value }) }).toString()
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
        if (!start.value && !got.accounts?.length) {
            const mine = got.trackers.find((t) => t.kind === got.place?.kind)
            kind.value = mine?.kind ?? (got.trackers.length === 1 ? got.trackers[0].kind : '')
            // The address a person typed for a project that Reel asked for or made, never one of the project's file, nor the
            // one a tracker has itself: a token typed for another tracker would go there.
            typed.value = mine && !mine.address ? got.place!.address : ''
        }
        start.value = got
        unread.value = ''
    } catch {
        unread.value = 'Reel does not answer. Reload the page to try again.'
    }
}
onMounted(begin)
const which = computed(() => start.value?.accounts ?? [])
const steps = computed(() => !!start.value && !which.value.length && (!start.value.reason || start.value.byHand))

// The tracker, its address and the token.
const words = computed(() => start.value?.trackers.find((t) => t.kind === kind.value) ?? null)
const typed = ref('')
const tracker = computed(() => words.value?.address || typed.value.trim().replace(/\/+$/, ''))
/** Whose the token of a program is. */
const as = ref('')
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

/** How the last request for a project ended. */
const last = ref({ why: '', unnamed: false })
function ended({ place: how, why, unnamed }: PlaceEnd) {
    if (!start.value) return
    start.value.place = how
    last.value = { why, unnamed }
    if (how?.state === 'made' && how.kind === kind.value && how.address === tracker.value) place.value = { id: how.id, name: how.name, short: how.short, page: how.page }
}

// The columns, and what leads to them.
const place = ref<ListedPlace | null>(null)
const fields = ref<StateField[]>([])
const field = ref('')
const columns = ref<string[]>([])
const leads = ref<Record<string, string>>({})
const policy = ref('forward')
const reading = useStep()
/** What a section knows a field by. */
const key = (f: StateField) => f.id || f.name
const picked = computed(() => fields.value.find((f) => key(f) === field.value))
const values = computed(() => picked.value?.columns ?? [])
const known = computed(() => values.value.map((c) => c.name))
const left = computed(() => known.value.filter((c) => !columns.value.includes(c)))
const events = computed<BoardMove[]>(() => {
    const of = (event: string, stage = '') => ({ event, stage, column: leads.value[event + ' ' + stage] ?? '' })
    return [of('started'), of('opened'), ...(start.value?.stages ?? []).flatMap((s) => [of('waiting', s), of('ended', s)]), of('merged')]
})
watch([kind, tracker], () => (place.value = null))
watch(() => place.value?.id, () => {
    // Another project or board begins the choices anew, also where its field has the key of the last one.
    field.value = ''
    void readFields()
})
/** Reads the columns of the chosen place. Read once more, what a person chose stays as far as the columns are still there. */
async function readFields() {
    fields.value = []
    reading.drop()
    if (!place.value) return
    const got = await reading.step(ask<{ fields: StateField[]; error: string }>(to('/fields', { address: tracker.value, place: place.value.id })))
    if (!got || got.error) return
    fields.value = got.fields
    if (!picked.value) {
        field.value = got.fields.length === 1 ? key(got.fields[0]) : ''
        return
    }
    columns.value = columns.value.filter((c) => known.value.includes(c))
    leads.value = Object.fromEntries(Object.entries(leads.value).filter(([, to]) => columns.value.includes(to)))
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
const unfit = computed(() => picked.value?.unfit ?? [])

const draft = computed(() => ({
    address: tracker.value, place: place.value?.id ?? '', page: place.value?.page ?? '', field: field.value, columns: columns.value,
    ids: Object.fromEntries(values.value.filter((c) => c.id && columns.value.includes(c.name)).map((c) => [c.name, c.id])), policy: policy.value, moves: events.value.filter((e) => e.column),
}))
const ready = computed(() => !!picked.value && draft.value.moves.length > 0)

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
watch(place, (now) => (issue.value = now ? (now.short && now.short + '-') + '1' : ''))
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
    post(to(''), { ...draft.value, digest: preview.value!.digest }, {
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
    <p v-if="start?.byHand" class="c2">The steps below still make the section, for you to put into the file.<template v-if="words?.where"> No {{ words.noun }} can be created from here until then.</template></p>
    <template v-if="which.length">
        <p class="c2">Choose the {{ start!.service }} account.</p>
        <ChooseAccount :logins="which" :busy="false" @choose="(account = $event), (start = null), begin()" />
    </template>
    <BoardAsked v-if="steps && start" :to="to" :place="start.place" :why="last.why" :unnamed="last.unnamed" @ended="ended" />
    <table v-if="steps && start" class="set-table board-setup">
        <tbody>
            <SettingRow v-if="start.trackers.length > 1" name="Tracker" field="board-tracker">
                <Dropdown id="board-tracker" v-model="kind" :options="start.trackers.map((t) => ({ value: t.kind, name: t.title }))" placeholder="Choose a tracker" />
                <template #means>Where the cards of your team stand.</template>
            </SettingRow>
            <SettingRow v-if="words && !words.address" :name="'Your ' + words.name" field="board-address">
                <input id="board-address" v-model="typed" type="text" inputmode="url" class="field" :placeholder="words.example" autocomplete="off" spellcheck="false" />
                <template #means>The address you open it at, as far as its first page.</template>
            </SettingRow>
            <BoardGiven v-if="words?.program" :key="kind" v-model="as" :to="to" :words="words" />
            <SettingRow v-else-if="words && tracker" name="Your token" field="board-token" :refusal="refused || saving.refusal.value">
                <template v-if="kept && !replacing">
                    <template v-if="kept.state === 'saved'">Saved {{ savedOn(kept.saved!) }}<template v-if="kept.as">, as {{ kept.as }}</template></template>
                    <p v-else-if="kept.reason" class="tone-fail" role="alert">{{ kept.reason }}</p>
                    <span class="line"><button type="button" class="btn" @click="replacing = true">Replace</button></span>
                </template>
                <form v-else class="line" @submit.prevent="save">
                    <input id="board-token" v-model="token" type="password" class="field" placeholder="Token" autocomplete="off" />
                    <button type="submit" class="btn" :class="{ primary: !picked }" :disabled="saving.busy.value || token === ''">Save</button>
                    <button v-if="replacing" type="button" class="btn" @click="(replacing = false), (token = '')">Keep the old one</button>
                </form>
                <template #means>
                    <template v-if="kept && !replacing">A token for this address is saved<template v-if="kept.as">, as {{ kept.as }}</template>.</template>
                    <template v-else>Your token goes to this address and is kept in the Keychain. {{ words.rights }} It may do more than Reel does with it: give it no other scope.</template>
                    <span v-if="kept?.projects.length"> There is one token for each address, so another one serves these projects too: {{ kept.projects.join(', ') }}.</span>
                </template>
            </SettingRow>
            <BoardPlace v-if="words && (words.program ? as : kept)" :key="kind + tracker + (kept?.saved ?? as)" v-model="place" :to="to" :words="words" :tracker="tracker" :made="start.place" :ended="ended" :creates="!start.byHand && !!words.where" @again="readFields" />
            <SettingRow v-if="place && (reading.busy.value || reading.failed.value || fields.length !== 1)" :name="fields.length ? 'Field of the column' : 'Columns'" field="board-field" :refusal="reading.failed.value">
                <p v-if="reading.busy.value" class="c2" role="status">Reading the columns</p>
                <button v-else-if="reading.failed.value" type="button" class="btn" @click="readFields">Try again</button>
                <p v-else-if="!fields.length">None: {{ words!.fieldless }}, so Reel cannot move them.</p>
                <Dropdown v-else id="board-field" v-model="field" :options="fields.map((f) => ({ value: key(f), name: f.name, note: f.columns.map((c) => c.name).join(', ') }))" placeholder="Choose a field" />
                <template v-if="fields.length" #means>The field of an issue whose value is the column of its card.</template>
            </SettingRow>
            <template v-if="picked">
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
                        {{ words!.columns.replace('{field}', () => picked?.name ?? '') }}{{ words!.effect && ' ' + words!.effect }} Take out what is no step of the way. One that you add, or lead an event to, stands last.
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
        <button v-if="picked" type="button" class="btn primary" :disabled="!ready || looking.busy.value" @click="show">{{ folder ? 'Show the section' : 'Show what is sent' }}</button>
        <button type="button" class="btn" @click="emit('close')">Leave the setup</button>
        <span v-if="picked && !ready" class="c3">Lead at least one event to a column.</span>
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
            <button v-if="folder" type="button" class="btn primary" @click="emit('put', { ...draft, kind, short: place!.short })">Put it into the connection</button>
            <button v-else type="button" class="btn primary" :disabled="busy" @click="send">{{ busy ? 'Sending' : 'Send and allow' }}</button>
            <button type="button" class="btn" @click="emit('close')">Leave the setup</button>
        </div>
    </div>
</template>
