<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Question, Waiting } from '../types'
import Icon from './Icon.vue'
import SendPreview from './SendPreview.vue'

/** What the run waits for the person to decide, and the ways to decide it. */
// address is the run's, where what it would send is asked for.
const props = defineProps<{ waiting: Waiting; runClass: string; busy: boolean; address?: string }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>] }>()

// One sentence for each need of the domain.
const sentence = computed(() => {
    const stage = props.waiting.stage || 'this stage'
    const sentences: Record<string, string> = {
        question: 'A question was asked at ' + stage + '.',
        circling: stage + ' has asked questions for the third time.',
        class: stage + (props.waiting.lower ? ' asks to lower' : ' raised') + ' the class of the task' + (props.waiting.raised ? ' to ' + props.waiting.raised : '') + '.',
        review: 'A review found a P0 or a P1.',
        attempts: 'No attempt is left at ' + stage + '.',
        unknown: 'Nobody knows how the last attempt of ' + stage + ' ended.',
        access: 'The executor of ' + stage + ' cannot be reached as it is set up.',
        send: 'Look at what goes out before it is sent.',
        verification: 'The verification did not pass.',
    }
    return sentences[props.waiting.need] ?? ''
})
// The questions say it themselves when they are shown.
const said = computed(() => (props.waiting.need === 'question' && props.waiting.questions.length ? '' : sentence.value))
// The engine gives the need itself as the reason when it has no more to say.
const more = computed(() => (props.waiting.reason === props.waiting.need ? '' : props.waiting.reason))

// The choice of each question: the number of an option, or the person's own words.
const chosen = ref<Record<string, number | 'own'>>({})
const own = ref<Record<string, string>>({})
/** The question the digits choose in. */
const active = ref(0)

// Another stop asks anew; the same stop, read again, keeps what the person chose.
watch(
    () => [props.waiting.node, props.waiting.stop, props.waiting.questions.map((q) => q.id).join()].join(),
    () => {
        chosen.value = Object.fromEntries(props.waiting.questions.map((q) => [q.id, q.options.indexOf(q.recommended)]))
        own.value = {}
        active.value = 0
    },
    { immediate: true },
)

const answerTo = (q: Question) => {
    const choice = chosen.value[q.id]
    return choice === 'own' ? (own.value[q.id] ?? '').trim() : (q.options[choice as number] ?? '')
}
const complete = computed(() => props.waiting.questions.every((q) => answerTo(q) !== ''))

function send(path: string, data: Record<string, unknown> = {}) {
    if (!props.busy) emit('act', path, { node: props.waiting.node, stop: props.waiting.stop, ...data })
}

function answer() {
    if (props.waiting.questions.length && complete.value) send('answer', { answers: props.waiting.questions.map((q) => ({ id: q.id, choice: answerTo(q) })) })
}

function choose(question: number, option: number) {
    chosen.value[props.waiting.questions[question].id] = option
    active.value = question
}

function write(question: number) {
    const q = props.waiting.questions[question]
    chosen.value[q.id] = own.value[q.id]?.trim() ? 'own' : q.options.indexOf(q.recommended)
    active.value = question
}

// Digits choose, Enter answers, unless the person is busy with something else on the page.
function key(event: KeyboardEvent) {
    if (!props.waiting.questions.length) return
    if (event.defaultPrevented || event.repeat || event.isComposing || event.metaKey || event.ctrlKey || event.altKey) return
    const at = event.target instanceof Element ? event.target : null
    if (at?.closest('input, textarea, select, [contenteditable]') || document.querySelector('[role="dialog"]')) return
    if (event.key === 'Enter') {
        // Another button or link does its own.
        if (at?.closest('button, a') && !at.closest('.option')) return
        event.preventDefault()
        answer()
        return
    }
    const option = Number(event.key) - 1
    const q = props.waiting.questions[active.value]
    if (!/^[1-9]$/.test(event.key) || !q || option >= q.options.length) return
    event.preventDefault()
    choose(active.value, option)
    active.value = Math.min(active.value + 1, props.waiting.questions.length - 1)
}
onMounted(() => window.addEventListener('keydown', key))
onBeforeUnmount(() => window.removeEventListener('keydown', key))
</script>

<template>
    <section class="dock" aria-label="Waiting for you">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you<template v-if="waiting.stage"> at {{ waiting.stage }}</template></p>
        <p v-if="waiting.error" class="tone-fail">{{ waiting.error }}</p>
        <p v-if="said"><b>{{ said }}</b></p>
        <p v-if="more" class="c2">{{ more }}</p>
        <p v-if="waiting.why" class="c2">{{ waiting.why }}</p>

        <template v-if="waiting.questions.length">
            <div v-for="(q, n) in waiting.questions" :key="waiting.stop + q.id" class="question" :class="{ active: waiting.questions.length > 1 && n === active }">
                <h2>{{ q.text }}</h2>
                <ol class="options">
                    <li v-for="(option, i) in q.options" :key="i">
                        <button type="button" class="option" :aria-pressed="chosen[q.id] === i" :disabled="busy" @click="choose(n, i)">
                            <span class="c3">{{ i + 1 }}.</span>
                            <span>
                                <b>{{ option }}</b>
                                <span v-if="option === q.recommended" class="c2 why">Recommended: {{ q.reason }}</span>
                            </span>
                        </button>
                    </li>
                </ol>
                <input
                    v-model="own[q.id]"
                    type="text"
                    class="field own"
                    :class="{ chosen: chosen[q.id] === 'own' }"
                    :aria-label="'Your own answer to: ' + q.text"
                    placeholder="Or your own answer"
                    :disabled="busy"
                    @input="write(n)"
                    @focus="active = n"
                    @keydown.enter.prevent="!$event.isComposing && !$event.repeat && answer()"
                />
            </div>
            <div class="actions">
                <button type="button" class="btn primary" :disabled="busy || !complete" @click="answer">Answer</button>
            </div>
        </template>

        <!-- Another stop asks anew; a refresh of the same one keeps what was read. -->
        <SendPreview
            v-else-if="waiting.need === 'send'"
            :key="waiting.node + ' ' + waiting.stop"
            :address="address ?? ''"
            :busy="busy"
            @send="(digest) => send('send', { digest })"
            @close="send('cancel')"
        />
        <div v-else-if="waiting.need === 'class'" class="actions">
            <button v-if="waiting.higher" type="button" class="btn primary" :disabled="busy" @click="send('class', { raise: true })">Start again as {{ waiting.raised }}</button>
            <button type="button" class="btn" :class="{ primary: !waiting.higher }" :disabled="busy" @click="send('class', { raise: false })">Continue as {{ runClass }}</button>
            <button type="button" class="btn" :disabled="busy" @click="send('cancel')">Close</button>
        </div>
        <div v-else-if="waiting.need === 'verification' || waiting.need === 'review'" class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="send('rework')">Send back to implement</button>
            <button type="button" class="btn" :disabled="busy" @click="send('repeat')">{{ waiting.need === 'review' ? 'Review again' : 'Verify again' }}</button>
            <button type="button" class="btn" :disabled="busy" @click="send('cancel')">Close</button>
        </div>
        <div v-else-if="['attempts', 'unknown', 'access'].includes(waiting.need)" class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="send('repeat')">Repeat</button>
            <button type="button" class="btn" :disabled="busy" @click="send('cancel')">Close</button>
        </div>
        <!-- A question that cannot be read leaves only the way out. -->
        <div v-else class="actions">
            <button type="button" class="btn" :disabled="busy" @click="send('cancel')">Close</button>
        </div>
    </section>
</template>
