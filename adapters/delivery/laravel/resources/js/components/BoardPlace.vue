<script setup lang="ts">
/** Where the cards stand: a project of the tracker from its list, or a new one, which one press makes there for good. */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ask, tell } from '../actions'
import { useStep, type ListedPlace, type PlaceEnd, type SetupPlace } from '../boardSetup'
import { choicesOf } from '../choice'
import Dropdown from './Dropdown.vue'
import Icon from './Icon.vue'
import SettingRow from './SettingRow.vue'

const props = defineProps<{
    /** The address of a step with what it asks about. */
    to: (step: string, query?: Record<string, string>) => string
    /** The address of the tracker, whose token is saved. */
    tracker: string
    /** What Reel asked the tracker for last. */
    made: SetupPlace | null
    /** Takes how a request for one ended. No event: the request may outlast this component, whose events reach nobody then. */
    ended: (made: SetupPlace | null) => void
    /** A section can be sent from here, so a project made for it is of use. */
    creates: boolean
}>()
const chosen = defineModel<ListedPlace | null>({ required: true })

const place = computed(() => props.made)
const open = computed(() => place.value?.state === 'asked')
const host = computed(() => props.tracker.replace(/^https:\/\//, ''))
const gone = new AbortController()
onBeforeUnmount(() => gone.abort())

const places = ref<ListedPlace[]>([])
const more = ref(false)
const sought = ref('')
const searched = ref(false)
const list = useStep()
async function load() {
    const search = sought.value.trim()
    const got = await list.step(ask<{ places: ListedPlace[]; more: boolean; error: string }>(props.to('/places', { address: props.tracker, search })))
    if (!got || got.error) return
    places.value = got.places
    more.value = got.more
    searched.value = !!search
}
void load()

const options = computed(() => {
    const mine = (p: ListedPlace) => place.value?.state === 'made' && place.value.address === props.tracker && place.value.id === p.id
    const all = chosen.value && !places.value.some((p) => p.id === chosen.value!.id) ? [chosen.value, ...places.value] : [...places.value]
    return all.sort((a, b) => Number(mine(b)) - Number(mine(a))).map((p) => ({ value: p.id, name: `${p.name} (${p.short})`, note: mine(p) ? 'Made by Reel' : undefined }))
})
const choose = (id: string) => (chosen.value = places.value.find((p) => p.id === id) ?? chosen.value)

const creating = ref(false)
const name = ref('')
const short = ref('')
const template = ref<'scrum' | 'kanban' | ''>('scrum')
const templates = { scrum: 'Scrum', kanban: 'Kanban', '': 'None' }
const shortFits = computed(() => /^[A-Z][A-Z0-9]{0,19}$/.test(short.value))
const named = computed(() => name.value.trim() && shortFits.value)

// Whether Reel would know the issues for those of a run is said before anything is made.
const says = ref('')
let asked = 0
watch(
    () => (creating.value ? (shortFits.value ? short.value : '') : (chosen.value?.short ?? '')),
    async (of) => {
        const mine = ++asked
        says.value = ''
        if (!of) return
        const got = await ask<{ says: string }>(props.to('/numbers', { short: of })).catch(() => ({ says: '' }))
        if (mine === asked) says.value = got.says
    },
    { immediate: true },
)

const making = useStep('Reel did not answer. Reload the page: Reel keeps how the request ended.')
const why = ref('')
const unnamed = ref(false)
async function end(request: Promise<PlaceEnd>) {
    why.value = ''
    const got = await making.step(request)
    if (!got || got.error) return
    props.ended(got.place)
    why.value = got.why
    unnamed.value = got.unnamed
    // Another project can be chosen while nobody knows whether this one was made.
    if (got.place) creating.value = false
    if (got.place?.state !== 'made') return
    chosen.value = { id: got.place.id, name: got.place.name, short: got.place.short }
    void load()
}
// The request goes on in Reel when the page is closed, so nothing here ends it.
const make = () => end(tell(props.to('/create'), new AbortController().signal, { address: props.tracker, name: name.value.trim(), short: short.value, template: template.value }))
const settle = (word: 'look' | 'absent' | 'mine' | 'theirs') => end(tell(props.to('/settle'), gone.signal, { short: place.value!.short, word }))
</script>

<!-- The names are the tracker's: interpolated only, never markup. -->
<template>
    <tr v-if="open && place">
        <td colspan="3">
            <div class="banner unsure" role="alert">
                <Icon name="unknown" class="tone-unknown" />
                <div class="banner-text">
                    <p>It is not known yet whether {{ place.name }} ({{ place.short }}) was made at {{ place.address }}. {{ why }}</p>
                    <p v-if="making.failed.value" class="tone-fail" role="alert">{{ making.failed.value }}</p>
                    <div class="set-actions">
                        <template v-if="unnamed">
                            <button type="button" class="btn" :disabled="making.busy.value" @click="settle('mine')">Yes, it is mine</button>
                            <button type="button" class="btn" :disabled="making.busy.value" @click="settle('theirs')">No, it is another's</button>
                        </template>
                        <template v-else>
                            <button type="button" class="btn" :disabled="making.busy.value" @click="settle('look')">Look again</button>
                            <button type="button" class="btn" :disabled="making.busy.value" @click="settle('absent')">It is not there</button>
                        </template>
                    </div>
                </div>
            </div>
        </td>
    </tr>
    <SettingRow name="Project in YouTrack" field="board-place" :refusal="list.failed.value">
        <p v-if="why && !open" class="tone-fail" role="alert">{{ why }}</p>
        <p v-if="creating && !open">A new one.</p>
        <template v-else>
            <p v-if="list.busy.value && !places.length" class="c2" role="status">Reading the projects</p>
            <template v-else>
                <Dropdown
                    v-if="options.length"
                    id="board-place"
                    :model-value="chosen?.id ?? ''"
                    :options="options"
                    placeholder="Choose a project"
                    search="Find a project"
                    @update:model-value="choose"
                />
                <p v-else-if="!list.failed.value" class="c2">{{ searched ? 'No project of this name.' : 'Your token sees no project.' }}</p>
                <form v-if="more || searched" class="line" @submit.prevent="load">
                    <input v-model="sought" type="search" class="field" placeholder="A part of its name" aria-label="Search all projects of YouTrack" autocomplete="off" />
                    <button type="submit" class="btn" :disabled="list.busy.value">Search</button>
                </form>
            </template>
            <span class="line">
                <button v-if="creates && !open" type="button" class="btn" @click="(creating = true), (chosen = null)">Create a project</button>
                <button v-if="list.failed.value" type="button" class="btn" @click="load">Try again</button>
            </span>
        </template>
        <template #means>
            Where the cards of this repository stand.
            <span v-if="more && !creating">Not all projects are listed: search for the others.</span>
            <p v-if="says && !creating" class="banner unsure" role="alert"><Icon name="unknown" class="tone-unknown" /><span class="banner-text">{{ says }}</span></p>
        </template>
    </SettingRow>
    <template v-if="creating && !open">
        <SettingRow name="Its name" field="board-new-name">
            <input id="board-new-name" v-model="name" type="text" class="field" maxlength="100" placeholder="Bookshelf" autocomplete="off" />
            <template #means>As your team will see it in YouTrack.</template>
        </SettingRow>
        <SettingRow name="Its short id" field="board-new-short">
            <input id="board-new-short" v-model="short" type="text" class="field mono" maxlength="20" placeholder="BOOK" autocomplete="off" spellcheck="false" @input="short = short.toUpperCase()" />
            <template #means>
                The numbers of its issues begin with it, as {{ shortFits ? short : 'BOOK' }}-1. Capital Latin letters and digits, a letter first.
                <p v-if="says" class="banner unsure" role="alert"><Icon name="unknown" class="tone-unknown" /><span class="banner-text">{{ says }}</span></p>
            </template>
        </SettingRow>
        <SettingRow name="Its template" field="board-new-template" :refusal="making.failed.value">
            <Dropdown id="board-new-template" v-model="template" :options="choicesOf(templates)" />
            <template #means>YouTrack makes the columns by it. As its help says, Scrum brings two boards, Kanban one, and none brings none: Reel makes no board of its own.</template>
        </SettingRow>
        <tr>
            <td colspan="3">
                <p v-if="named">
                    YouTrack will have a new project {{ name.trim() }} ({{ short }}) at {{ host }}, led by you, and others there may see it. Reel removes nothing in YouTrack: it stays there also when you take the connection back or disconnect the project.
                </p>
                <p v-if="making.busy.value" class="c2" role="status">Asking YouTrack. This may take a minute, and goes on when you leave the page.</p>
                <div class="set-actions">
                    <button type="button" class="btn primary" :disabled="!named || making.busy.value" @click="make">Create the project in YouTrack</button>
                    <button type="button" class="btn" :disabled="making.busy.value" @click="creating = false">Back to the list</button>
                </div>
            </td>
        </tr>
    </template>
</template>
