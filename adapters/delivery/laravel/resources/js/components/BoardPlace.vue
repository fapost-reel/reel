<script setup lang="ts">
/** Where the cards stand: a project or a board of the tracker from its list, or a new one, which one press makes there for good. */
import { computed, ref, watch } from 'vue'
import { ask, tell } from '../actions'
import { called, useStep, type ListedPlace, type PlaceEnd, type SetupPlace, type TrackerWords } from '../boardSetup'
import Dropdown from './Dropdown.vue'
import Icon from './Icon.vue'
import SettingRow from './SettingRow.vue'

const props = defineProps<{
    /** The address of a step with what it asks about. */
    to: (step: string, query?: Record<string, string>) => string
    words: TrackerWords
    /** The address of the tracker, whose token there is. */
    tracker: string
    /** What Reel asked the tracker for last. */
    made: SetupPlace | null
    /** Takes how a request for one ended. No event: the request may outlast this component, whose events reach nobody then. */
    ended: (how: PlaceEnd) => void
    /** A section can be sent from here, so a project made for it is of use. */
    creates: boolean
}>()
const chosen = defineModel<ListedPlace | null>({ required: true })
/** The person changed something in the tracker, so what was read of the chosen one is old. */
const emit = defineEmits<{ again: [] }>()

const noun = computed(() => props.words.noun)
const Noun = computed(() => noun.value.charAt(0).toUpperCase() + noun.value.slice(1))

const place = computed(() => props.made)
const open = computed(() => place.value?.state === 'asked')
const host = computed(() => props.tracker.replace(/^https:\/\//, ''))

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
const again = () => (emit('again'), load())
watch(() => place.value?.id, (made) => made && void load())

const options = computed(() => {
    const mine = (p: ListedPlace) => place.value?.state === 'made' && place.value.address === props.tracker && place.value.id === p.id
    const all = chosen.value && !places.value.some((p) => p.id === chosen.value!.id) ? [chosen.value, ...places.value] : [...places.value]
    return all.sort((a, b) => Number(mine(b)) - Number(mine(a))).map((p) => ({ value: p.id, name: called(p), note: mine(p) ? 'Made by Reel' : undefined }))
})
const choose = (id: string) => (chosen.value = places.value.find((p) => p.id === id) ?? chosen.value)

const creating = ref(false)
const name = ref('')
const short = ref('')
const template = ref(props.words.templates[0]?.value ?? '')
const fits = (id: string) => new RegExp(props.words.shortForm).test(id)
const shortFits = computed(() => fits(short.value))
/** Capitals where the tracker takes no small letters. */
function raise() {
    const raised = short.value.toUpperCase()
    if (!shortFits.value && fits(raised)) short.value = raised
}
const named = computed(() => name.value.trim() && (!props.words.short || shortFits.value))

// Whether Reel would know the issues for those of a run is said before anything is made.
const says = ref('')
let asked = 0
watch(
    // What the numbers begin with, "" for numbers alone; null while no project is named.
    () => (creating.value ? (!props.words.short ? '' : shortFits.value ? short.value : null) : (chosen.value?.short ?? null)),
    async (of) => {
        const mine = ++asked
        says.value = ''
        if (of === null) return
        const got = await ask<{ says: string }>(props.to('/numbers', { short: of })).catch(() => ({ says: '' }))
        if (mine === asked) says.value = got.says
    },
    { immediate: true },
)

const making = useStep('Reel did not answer. Reload the page: Reel keeps how the request ended.')
async function make() {
    // The request goes on in Reel when the page is closed, so nothing here ends it.
    const request = tell<PlaceEnd>(props.to('/create'), new AbortController().signal, { address: props.tracker, name: name.value.trim(), short: short.value, template: template.value })
    const got = await making.step(request)
    if (!got || got.error) return
    // Another project can be chosen while nobody knows whether this one was made.
    if (got.place) creating.value = false
    props.ended(got)
}
</script>

<!-- The names are the tracker's: interpolated only, never markup. -->
<template>
    <SettingRow :name="Noun + ' in ' + words.name" field="board-place" :refusal="list.failed.value">
        <p v-if="creating && !open">A new one.</p>
        <template v-else>
            <p v-if="list.busy.value && !places.length" class="c2" role="status">Reading the {{ noun }}s</p>
            <template v-else>
                <Dropdown
                    v-if="options.length"
                    id="board-place"
                    :model-value="chosen?.id ?? ''"
                    :options="options"
                    :placeholder="'Choose a ' + noun"
                    :search="'Find a ' + noun"
                    @update:model-value="choose"
                />
                <p v-else-if="!list.failed.value" class="c2">{{ searched ? `No ${noun} of this name.` : words.none }}</p>
                <form v-if="more || searched" class="line" @submit.prevent="load">
                    <input v-model="sought" type="search" class="field" placeholder="A part of its name" :aria-label="`Search all ${noun}s of ${words.name}`" autocomplete="off" />
                    <button type="submit" class="btn" :disabled="list.busy.value">Search</button>
                </form>
            </template>
            <span class="line">
                <button v-if="creates && !open" type="button" class="btn" @click="(creating = true), (chosen = null)">Create a {{ noun }}</button>
                <a v-if="words.site" class="btn" :href="words.site" target="_blank" rel="noopener">Open the {{ noun }}s in {{ words.name }}</a>
                <button v-if="list.failed.value" type="button" class="btn" @click="load">Try again</button>
                <button v-else-if="words.site" type="button" class="btn" :disabled="list.busy.value" @click="again">Read again</button>
            </span>
        </template>
        <template #means>
            Where the cards of this repository stand.
            <span v-if="more && !creating">Not all {{ noun }}s are listed: search for the others.</span>
            <span v-if="chosen && words.issues && !creating"> Reel adds no issues to it: {{ words.issues }}.</span>
            <p v-if="says && !creating" class="banner unsure" role="alert"><Icon name="unknown" class="tone-unknown" /><span class="banner-text">{{ says }}</span></p>
        </template>
    </SettingRow>
    <template v-if="creating && !open">
        <SettingRow name="Its name" field="board-new-name">
            <input id="board-new-name" v-model="name" type="text" class="field" maxlength="100" placeholder="Bookshelf" autocomplete="off" />
            <template #means>
                As your team will see it in {{ words.name }}.
                <p v-if="says && !words.short" class="banner unsure" role="alert"><Icon name="unknown" class="tone-unknown" /><span class="banner-text">{{ says }}</span></p>
            </template>
        </SettingRow>
        <SettingRow v-if="words.short" name="Its short id" field="board-new-short">
            <input id="board-new-short" v-model="short" type="text" class="field mono" :placeholder="words.short" autocomplete="off" spellcheck="false" @input="raise" />
            <template #means>
                The numbers of its issues begin with it, as {{ shortFits ? short : words.short }}-1. {{ words.shortSays }}
                <p v-if="says" class="banner unsure" role="alert"><Icon name="unknown" class="tone-unknown" /><span class="banner-text">{{ says }}</span></p>
            </template>
        </SettingRow>
        <SettingRow v-if="words.templates.length" name="Its template" field="board-new-template">
            <Dropdown id="board-new-template" v-model="template" :options="words.templates" />
            <template #means>{{ words.templated }}</template>
        </SettingRow>
        <tr>
            <td colspan="3">
                <p v-if="named">
                    {{ words.name }} will have a new {{ noun }} {{ called({ name: name.trim(), short }) }} {{ words.where.replace('{host}', host) }}, and others there may see it.
                    <template v-if="words.issues">Reel removes nothing in {{ words.name }}. It adds no issues either: {{ words.issues }}.</template>
                    <template v-else>Reel removes nothing in {{ words.name }}: it stays there also when you take the connection back or disconnect the project.</template>
                </p>
                <p v-if="making.busy.value" class="c2" role="status">Asking {{ words.name }}. This may take a minute, and goes on when you leave the page.</p>
                <p v-if="making.failed.value" class="tone-fail" role="alert">{{ making.failed.value }}</p>
                <div class="set-actions">
                    <button type="button" class="btn primary" :disabled="!named || making.busy.value" @click="make">Create the {{ noun }} in {{ words.name }}</button>
                    <button type="button" class="btn" :disabled="making.busy.value" @click="creating = false">Back to the list</button>
                </div>
            </td>
        </tr>
    </template>
</template>
