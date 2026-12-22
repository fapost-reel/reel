<script setup lang="ts">
import { computed } from 'vue'
import type { Waiting } from '../types'
import Icon from './Icon.vue'

/** What the run waits for the person to decide. It only shows: nothing here answers. */
const props = defineProps<{ waiting: Waiting }>()

// One sentence for each need of the domain.
const sentence = computed(() => {
    const stage = props.waiting.stage || 'this stage'
    const sentences: Record<string, string> = {
        question: 'A question was asked at ' + stage + '.',
        circling: stage + ' has asked questions for the third time.',
        class: 'The analysis raised the class of the task.',
        attempts: 'No attempt is left at ' + stage + '.',
        unknown: 'Nobody knows how the last attempt of ' + stage + ' ended.',
        access: 'The executor of ' + stage + ' cannot be reached as it is set up.',
    }
    return sentences[props.waiting.need] ?? ''
})
// The questions say it themselves when they are shown.
const said = computed(() => (props.waiting.need === 'question' && props.waiting.questions.length ? '' : sentence.value))
// The engine gives the need itself as the reason when it has no more to say.
const more = computed(() => (props.waiting.reason === props.waiting.need ? '' : props.waiting.reason))
</script>

<template>
    <section class="dock" aria-label="Waiting for you">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you<template v-if="waiting.stage"> at {{ waiting.stage }}</template></p>
        <p v-if="waiting.error" class="tone-fail">{{ waiting.error }}</p>
        <div v-for="q in waiting.questions" :key="q.id" class="question">
            <h2>{{ q.text }}</h2>
            <ol class="options">
                <li v-for="(option, i) in q.options" :key="option">
                    <span class="c3">{{ i + 1 }}.</span>
                    <span>
                        <b>{{ option }}</b>
                        <span v-if="option === q.recommended" class="c2 why">Recommended: {{ q.reason }}</span>
                    </span>
                </li>
            </ol>
        </div>
        <p v-if="said"><b>{{ said }}</b></p>
        <p v-if="more" class="c2">{{ more }}</p>
        <p class="c2">Answering from this page is not possible yet.</p>
    </section>
</template>
