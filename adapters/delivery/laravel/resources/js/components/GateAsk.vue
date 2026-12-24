<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { Gate } from '../types'

/**
 * The questions of a design and the two ways out of its gate. A yes takes every recommendation, so
 * it is offered only while nothing differs from them; what differs sends the design back.
 */
// Another stop or text is another component: its parent keys it by both.
const props = defineProps<{ gate: Gate; busy: boolean }>()
const emit = defineEmits<{
    approve: [digest: string]
    answer: [data: { digest: string; choices: { id: string; choice: string }[]; remark: string }]
    close: []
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

const approve = () => !props.busy && !changed.value && emit('approve', props.gate.digest)
const sendBack = () => !props.busy && changed.value && emit('answer', { digest: props.gate.digest, choices: choices.value, remark: remark.value.trim() })

// Digits choose, as at any question. No key answers here: a yes to a design is pressed.
function key(event: KeyboardEvent) {
    if (props.busy || event.defaultPrevented || event.repeat || event.metaKey || event.ctrlKey || event.altKey) return
    const at = event.target instanceof Element ? event.target : null
    if (at?.closest('input, textarea, select, [contenteditable]') || document.querySelector('[role="dialog"]')) return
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
    <textarea v-model="remark" class="field remark" rows="2" maxlength="4000" aria-label="Remark on the whole design" placeholder="Remark on the whole design" :disabled="busy" />
    <div class="actions stay">
        <button type="button" class="btn" :class="{ primary: !changed }" :disabled="busy || changed" @click="approve">Approve the design</button>
        <button type="button" class="btn" :class="{ primary: changed }" :disabled="busy || !changed" @click="sendBack">Send back to design</button>
        <button type="button" class="btn" :disabled="busy" @click="emit('close')">Close</button>
    </div>
</template>
