<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { tooLong } from '../diff'
import { useForge } from '../forge'
import { editable, link, type Draft, type Kept } from '../knowledge'
import TeamDiff from './TeamDiff.vue'

/** The edit of one document in force: the way into it, the text, and what it changes before it is sent. */
const props = defineProps<{
    doc: Kept
    /** What the person wrote and has not sent through. */
    draft?: Draft
    /** Whether the text stands open, and whether it was changed on the main branch since it was begun. */
    open: boolean
    changed: boolean
    /** An earlier edit holds the document and is not passed over; again says that it can be. */
    held: boolean
    again: boolean
    /** Why no edit can be begun, and why none can be sent now; "" when one can. */
    forbidden: string
    hindered: string
    /** What a yes does at the level of the project. */
    sends: string
    /** Why the last sending of this edit was refused. */
    refused: string
    busy: boolean
}>()
const emit = defineEmits<{ open: [again: boolean]; write: [text: string]; take: []; close: []; discard: []; send: [] }>()

const forge = useForge()
const was = computed(() => editable(props.doc))
const text = computed(() => props.draft?.text ?? was.value)

const compared = ref(false)
/** A difference with a text that is another by now is not shown. */
const comparing = computed(() => compared.value && !!props.draft && !props.changed)
const long = computed(() => comparing.value && tooLong(was.value, text.value))

const own = ref<HTMLElement>()
// The pressed button goes with its press, so the focus is handed on.
async function to(place: string) {
    await nextTick()
    ;(own.value?.querySelector<HTMLElement>(place) ?? document.querySelector<HTMLElement>('.know-head h2'))?.focus()
}
function begin(again: boolean) {
    compared.value = false
    emit('open', again)
    void to('textarea')
}
function compare() {
    compared.value = true
    if (props.changed) emit('take')
    void to('h3')
}
function back() {
    compared.value = false
    void to('textarea')
}
function leave(how: 'close' | 'discard') {
    if (how === 'close') emit('close')
    else emit('discard')
    void to('.know-begin')
}
</script>

<!-- The person's and the document's own words: interpolated only, never markup. -->
<template>
    <div ref="own" class="know-edit">
        <template v-if="!open">
            <p v-if="doc.fixed" class="c2 know-note">{{ doc.fixed }}</p>
            <template v-else-if="held">
                <p class="know-note">
                    Your edit is not merged yet. {{ doc.held!.reason }}
                    <a v-if="link(doc.held!.url)" :href="link(doc.held!.url)" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ doc.held!.number }}</a>
                    <code v-else>{{ doc.held!.branch }}</code>
                </p>
                <button v-if="again" type="button" class="btn know-begin" @click="begin(true)">Edit again</button>
            </template>
            <p v-else-if="forbidden && !draft" class="c2 know-note">{{ forbidden }}</p>
            <button v-else type="button" class="btn know-begin" @click="begin(false)">Edit</button>
        </template>
        <template v-else>
            <p v-if="changed" class="know-note" role="status">This document was changed on the main branch since you began. Your text is kept.</p>
            <!-- Hidden and not taken away, so that the cursor and what can be undone stay. -->
            <div v-show="!comparing" class="know-text">
                <p v-if="doc.type === 'adr'" class="c2 know-note">A decision that changes is a new document. Mend only its words here.</p>
                <textarea
                    class="field" name="text" :aria-label="'The text of ' + doc.title + ', in Markdown'" :value="text" :readonly="busy"
                    @input="emit('write', ($event.target as HTMLTextAreaElement).value)"
                ></textarea>
                <p v-if="doc.head" class="c2 know-note">Reel keeps the front matter as it is and marks the document as reviewed today.</p>
            </div>
            <section v-if="comparing" class="know-text">
                <h3 tabindex="-1">What you changed</h3>
                <template v-if="long">
                    <p class="c2 know-note">Too long to compare line by line, so here is your whole text. What it takes away is not shown.</p>
                    <pre class="artifact-text whole">{{ text }}</pre>
                </template>
                <TeamDiff v-else :old="was" :new="text" />
            </section>
        </template>
        <p v-if="refused" class="tone-fail know-note" role="alert">{{ refused }}</p>
        <div v-if="open" class="actions">
            <template v-if="comparing">
                <button type="button" class="btn primary" :disabled="busy || !!hindered" @click="emit('send')">{{ busy ? 'Sending' : 'Send the edit' }}</button>
                <button type="button" class="btn" :disabled="busy" @click="back">Back to the text</button>
                <span class="c2">{{ hindered || sends }}</span>
            </template>
            <template v-else>
                <button type="button" class="btn primary" :disabled="!draft" @click="compare">{{ changed ? 'Compare with the text of now' : 'See the difference' }}</button>
                <button type="button" class="btn" @click="leave('close')">Close</button>
                <button v-if="draft" type="button" class="btn ghost" @click="leave('discard')">Discard the edit</button>
                <span v-else class="c2">Nothing is changed yet.</span>
            </template>
        </div>
    </div>
</template>
