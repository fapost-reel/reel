<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { minutes } from '../format'
import { causeChoices } from '../history'
import type { Agreed, DocumentKind, Gate } from '../types'
import CancelAsk from './CancelAsk.vue'
import Dropdown from './Dropdown.vue'

/**
 * The questions of a design and the two ways out of its gate. A yes takes every recommendation, so
 * it is offered only while nothing differs from them; what differs sends the design back.
 */
// Another stop or text is another component: its parent keys it by both.
// unread are the documents nobody opened since the gate stands: a yes is to what was read.
// agreement is what a conversation left, talking that one is open somewhere.
const props = defineProps<{ gate: Gate; busy: boolean; agreement?: Agreed | null; agreedAt?: string; talking?: boolean; unread?: DocumentKind[] }>()
const emit = defineEmits<{
    approve: [digest: string]
    read: [document: DocumentKind]
    answer: [data: { digest: string; choices: { id: string; choice: string }[]; remark: string; about: string; draft: string; cause: string }]
    discuss: [node: string, stage: string]
    cancel: [data: Record<string, unknown>]
}>()

// The recommendation is the option it starts with, when a mark and not a word follows: "Not now" is
// no "No". When there is none, an option of its own.
const names = (said: string, option: string) => said.startsWith(option) && /^\s*($|\(|[,.;:–—-](\s|$))/.test(said.slice(option.length))
const asked = computed(() =>
    props.gate.questions.map((q) => {
        const [match] = q.options.filter((o) => names(q.recommended, o)).sort((a, b) => b.length - a.length)
        return { ...q, options: match ? q.options : [q.recommended, ...q.options], rec: match ? q.options.indexOf(match) : 0 }
    }),
)
type Asked = (typeof asked.value)[number]

// The choice of each question: the number of an option, or the person's own words.
const chosen = ref<Record<string, number | 'own'>>(Object.fromEntries(asked.value.map((q) => [q.text, q.rec])))
const own = ref<Record<string, string>>({})
const remark = ref('')
/** Why the gate is sent back; nothing until the person says. */
const cause = ref('')
// Several documents are shown at T4, and the remark is on one of them.
const several = computed(() => props.gate.documents.length > 1)
const documents: { kind: DocumentKind; name: string; stage: string }[] = [
    { kind: 'design', name: 'Design', stage: 'design' },
    { kind: 'specification', name: 'Specification', stage: 'specify' },
    { kind: 'alternatives', name: 'Alternatives', stage: 'alternatives' },
]
const about = ref<DocumentKind>('design')
/** The document the answer is on: without a remark there is none to name. */
const on = computed(() => (several.value && remark.value.trim() ? about.value : ''))
const backTo = computed(() => documents.find((d) => d.kind === on.value)?.stage ?? 'design')
/** The documents a conversation can be had about: those the gate shows. */
const shown = computed(() => props.gate.documents.map((g) => ({ ...documents.find((d) => d.kind === g.kind)!, node: g.node })))
/** The digest of the agreement whose text the remark holds, "" for none, and that text as it came. */
const taken = ref('')
let came = ''
/** The remark is the person's, and a new agreement waits for their word. */
const asks = ref(false)

/** The agreement of a gate's own document; one about another stage has its own place. */
const agreed = computed(() => {
    const draft = props.agreement
    return draft && documents.some((d) => d.stage === draft.stage) ? draft : null
})
function take() {
    const draft = agreed.value!
    remark.value = came = draft.text
    taken.value = draft.digest
    about.value = documents.find((d) => d.stage === draft.stage)!.kind
    asks.value = false
}
watch(
    () => agreed.value?.digest,
    (digest) => {
        if (!digest) return (taken.value = ''), void (asks.value = false)
        // Only what the person has not written themselves gives way without a word.
        if (!remark.value.trim() || remark.value === came) take()
        else asks.value = true
    },
    { immediate: true },
)
/** The question the digits choose in. */
const active = ref(0)

const answerTo = (q: Asked) => {
    const choice = chosen.value[q.text]
    return choice === 'own' ? (own.value[q.text] ?? '').trim() : q.options[choice]
}
const choices = computed(() => asked.value.filter((q) => answerTo(q) !== q.options[q.rec]).map((q) => ({ id: q.text, choice: answerTo(q) })))
const changed = computed(() => choices.value.length > 0 || remark.value.trim() !== '')

function choose(question: number, option: number) {
    chosen.value[asked.value[question].text] = option
    active.value = question
}

function write(question: number) {
    const q = asked.value[question]
    chosen.value[q.text] = own.value[q.text]?.trim() ? 'own' : q.rec
    active.value = question
}

const left = computed(() => documents.filter((d) => props.unread?.includes(d.kind)))
const approve = () => !props.busy && !changed.value && !left.value.length && emit('approve', props.gate.digest)
/** The agreement the answer confirms: the one whose text the remark holds. */
const confirms = () => (agreed.value && agreed.value.digest === taken.value && remark.value.trim() ? taken.value : '')
const sendBack = () => !props.busy && changed.value && cause.value && emit('answer', { digest: props.gate.digest, choices: choices.value, remark: remark.value.trim(), about: on.value, draft: confirms(), cause: cause.value })

// Digits choose, as at any question, but only from inside the decision: it may be out of sight.
// No key answers here: a yes is pressed.
function key(event: KeyboardEvent) {
    if (props.busy || event.defaultPrevented || event.repeat || event.metaKey || event.ctrlKey || event.altKey) return
    const at = event.target instanceof Element ? event.target : null
    if (!at?.closest('.dock') || at.closest('input, textarea, select, [contenteditable]') || document.querySelector('[role="dialog"]')) return
    const option = Number(event.key) - 1
    const q = asked.value[active.value]
    if (!/^[1-9]$/.test(event.key) || !q || option >= q.options.length) return
    event.preventDefault()
    choose(active.value, option)
    active.value = Math.min(active.value + 1, asked.value.length - 1)
}
onMounted(() => window.addEventListener('keydown', key))
onBeforeUnmount(() => window.removeEventListener('keydown', key))
</script>

<template>
    <p v-if="!asked.length" class="c2">The design asks nothing: it only needs your yes.</p>
    <div v-for="(q, n) in asked" :key="q.text" class="question" :class="{ active: asked.length > 1 && n === active }">
        <h2>{{ q.text }}</h2>
        <p v-if="q.context" class="c2">{{ q.context }}</p>
        <ol class="options">
            <li v-for="(option, i) in q.options" :key="i">
                <button type="button" class="option" :aria-pressed="chosen[q.text] === i" :disabled="busy" @click="choose(n, i)">
                    <span class="c3">{{ i + 1 }}.</span>
                    <b>{{ option }}</b>
                </button>
            </li>
        </ol>
        <p class="c2">Recommended: {{ q.recommended }}</p>
        <input
            v-model="own[q.text]"
            type="text"
            class="field own"
            :class="{ chosen: chosen[q.text] === 'own' }"
            :aria-label="'Your own answer to: ' + q.text"
            placeholder="Or your own answer"
            maxlength="4000"
            :disabled="busy"
            @input="write(n)"
            @focus="active = n"
        />
    </div>
    <div v-if="several" class="remark-on">
        <span class="c2">Remark on</span>
        <div class="seg" role="group" aria-label="Remark on">
            <button v-for="d in documents" :key="d.kind" type="button" :aria-pressed="about === d.kind" :disabled="busy" @click="about = d.kind">{{ d.name }}</button>
        </div>
    </div>
    <div v-if="asks" class="banner quiet" role="status">
        <span class="banner-text">You have a remark typed. Replace it with the agreed text?</span>
        <button type="button" class="btn small" :disabled="busy" @click="take">Replace it</button>
        <button type="button" class="btn small" :disabled="busy" @click="asks = false">Keep mine</button>
    </div>
    <p v-else-if="agreed && taken === agreed.digest">
        <b>From the conversation<template v-if="agreedAt">, {{ minutes(Date.parse(agreedAt)) }}</template>.</b>
        <span class="c2"> Change it as you like. It goes to the {{ agreed.stage }} as your words, and nothing is approved by it.</span>
    </p>
    <p v-else-if="agreed" class="c2">
        The text you agreed on is not in your remark. Sending back without it drops it. <button type="button" class="btn small" :disabled="busy" @click="take">Use it</button>
    </p>
    <textarea
        v-model="remark"
        class="field remark"
        :rows="taken ? 6 : 2"
        maxlength="4000"
        :aria-label="'Remark on the whole ' + (several ? about : 'design')"
        :placeholder="'Remark on the whole ' + (several ? about : 'design')"
        :disabled="busy"
    />
    <p v-if="agreement" class="c2">Approving drops what you agreed in the conversation.</p>
    <p v-if="left.length && !changed" class="c2 gate-unread">
        Open {{ several ? 'each text' : 'the design' }} before you approve it:
        <button v-for="d in left" :key="d.kind" type="button" class="btn small" @click="emit('read', d.kind)">Open the {{ d.kind }}</button>
    </p>
    <!-- Asked for only once there is something to send back. -->
    <Dropdown v-if="changed" v-model="cause" :options="causeChoices(true)" label="Why it is sent back" placeholder="Why is it sent back?" :disabled="busy" />
    <div class="actions">
        <button type="button" class="btn" :class="{ primary: !changed }" :disabled="busy || changed || !!left.length" @click="approve">{{ several ? 'Approve all three' : 'Approve the design' }}</button>
        <button type="button" class="btn" :class="{ primary: changed }" :disabled="busy || !changed || !cause" @click="sendBack">Send back to {{ backTo }}</button>
        <CancelAsk :busy="busy" @cancel="emit('cancel', $event)" />
        <span class="discuss-gate">
            <button v-for="d in shown" :key="d.kind" type="button" class="btn" :disabled="busy || talking" @click="emit('discuss', d.node, d.stage)">Discuss the {{ d.kind }}</button>
        </span>
    </div>
</template>
