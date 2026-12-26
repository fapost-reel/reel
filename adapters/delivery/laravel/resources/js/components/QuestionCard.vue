<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { WaitingQuestion } from '../types'

/**
 * A run's questions with their options, as the run's page asks them, filled with an agent's draft
 * where there is one. It reads no keys of the window: several stand on one page.
 */
const props = defineProps<{ questions: WaitingQuestion[]; draft: { id: string; choice: string }[] | null; stop: number; busy: boolean }>()
const emit = defineEmits<{ answer: [answers: { id: string; choice: string }[]] }>()

// The choice of each question: the number of an option, or the person's own words.
const chosen = ref<Record<string, number | 'own'>>({})
const own = ref<Record<string, string>>({})
// What the person chose or typed is theirs: a draft that arrives under it does not take its place.
let touched = false
function fill() {
    chosen.value = {}
    own.value = {}
    for (const q of props.questions) {
        const drafted = props.draft?.find((a) => a.id === q.id)?.choice
        const option = q.options.indexOf(drafted ?? q.recommended)
        if (drafted !== undefined && option < 0) {
            chosen.value[q.id] = 'own'
            own.value[q.id] = drafted
        } else chosen.value[q.id] = option
    }
}
// Another stop fills the card anew; a reload of the same one keeps what was typed.
watch(
    () => JSON.stringify([props.stop, props.questions.map((q) => q.id)]),
    () => {
        touched = false
        fill()
    },
    { immediate: true },
)
watch(
    () => JSON.stringify(props.draft),
    () => {
        if (!touched) fill()
    },
)

function answerTo(q: WaitingQuestion) {
    const choice = chosen.value[q.id]
    return choice === 'own' ? (own.value[q.id] ?? '').trim() : (q.options[choice as number] ?? '')
}
const complete = computed(() => props.questions.every((q) => answerTo(q) !== ''))

function pick(q: WaitingQuestion, option: number) {
    touched = true
    chosen.value[q.id] = option
}

function write(q: WaitingQuestion) {
    touched = true
    chosen.value[q.id] = own.value[q.id]?.trim() ? 'own' : q.options.indexOf(q.recommended)
}

function send() {
    if (!props.busy && complete.value) emit('answer', props.questions.map((q) => ({ id: q.id, choice: answerTo(q) })))
}
</script>

<!-- The questions and the draft hold the agents' words: interpolated only, never markup. -->
<template>
    <div v-for="q in questions" :key="q.id" class="question">
        <p><b>{{ q.text }}</b></p>
        <ol class="options">
            <li v-for="(option, i) in q.options" :key="i">
                <button type="button" class="option" :aria-pressed="chosen[q.id] === i" :disabled="busy" @click="pick(q, i)">
                    <span>{{ option }}</span>
                </button>
            </li>
        </ol>
        <p v-if="q.recommended" class="c2">Recommended: {{ q.recommended }}{{ q.reason ? ', ' + q.reason : '' }}</p>
        <input
            v-model="own[q.id]" type="text" class="field own" :class="{ chosen: chosen[q.id] === 'own' }"
            :aria-label="'Your own answer to: ' + q.text" placeholder="Or your own answer" :disabled="busy"
            @input="write(q)" @keydown.enter.prevent="!$event.isComposing && !$event.repeat && send()"
        />
    </div>
    <div class="actions">
        <button type="button" class="btn primary" :disabled="busy || !complete" @click="send">Send answer</button>
        <slot />
    </div>
</template>
