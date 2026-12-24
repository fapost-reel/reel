<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { ref } from 'vue'
import { useAction } from '../actions'
import { moment } from '../format'
import { useReading } from '../reading'
import type { CheckAnswer, IssueSeen, Tracker } from '../types'
import TrackerConsent from './TrackerConsent.vue'

/**
 * Whether the issue of a task says something else than it did when the task was created. It is read
 * only on the button, since a reading spends tokens. Everything of the issue is other people's text.
 */
const props = defineProps<{ project: string; task: string; issue: IssueSeen; tracker?: Tracker }>()

const address = (path: string) => '/projects/' + props.project + path
const { busy, refusal, post } = useAction()
const { reading, failed, read, stop } = useReading()
const answer = ref<CheckAnswer>()
const kinds = { edited: 'Edited', new: 'New', removed: 'Removed' }

async function check() {
    if (reading.value) return
    answer.value = undefined
    refusal.value = ''
    const got = await read<CheckAnswer>(props.issue.number, address('/tasks/' + encodeURIComponent(props.task) + '/issue'))
    if (!got) return
    answer.value = got
    // The page leaves the tracker out until it is asked for.
    if (got.state === 'consent') router.reload({ only: ['tracker'] })
}

// Refused, the file may be another by now, so it is read anew. Allowed, the person presses again.
const allow = () => post(address('/tracker'), { digest: props.tracker!.digest }, {
    onSuccess: () => (answer.value = undefined),
    onError: () => router.reload({ only: ['tracker'] }),
})
</script>

<template>
    <section class="issue-change" aria-label="The issue of this task">
        <p v-if="!issue.readAt" class="c2">Issue {{ issue.number }}. {{ issue.why }}</p>
        <template v-else>
            <div class="issue-row">
                <p>Issue {{ issue.number }}, read for this task <time :datetime="issue.readAt">{{ moment(issue.readAt) }}</time></p>
                <button type="button" class="btn" :disabled="!!reading" @click="check">Check for changes</button>
                <button v-if="reading" type="button" class="btn ghost" @click="stop">Stop</button>
            </div>
            <p class="c3">Checking spends tokens. The brief stays as it is.</p>
            <p v-if="reading" class="c2" role="status">Reading {{ reading }}…</p>
            <p v-if="failed" class="field-error" role="alert">{{ failed }}</p>
        </template>

        <p v-if="refusal" class="field-error" role="alert">{{ refusal }}</p>
        <p v-if="answer?.state === 'refused'" class="field-error" role="alert">{{ answer.message }}</p>
        <template v-else-if="answer?.state === 'consent'">
            <p class="c2" role="status">{{ answer.message }}</p>
            <TrackerConsent v-if="tracker?.state === 'consent'" :tracker="tracker" :busy="busy" @allow="allow" />
        </template>
        <template v-else-if="answer">
            <p :class="answer.state === 'same' ? 'c2' : 'issue-said'" role="status">{{ answer.message }}</p>
            <div v-for="(c, n) in answer.changes" :key="n" class="issue-one">
                <h3>{{ c.what }} <span class="tag">{{ kinds[c.kind] }}</span></h3>
                <p v-if="c.hidden" class="c2">Its visibility is limited: read it in the tracker.</p>
                <template v-else>
                    <template v-if="c.kind !== 'new'">
                        <p class="c3">Then</p>
                        <div class="issue-text" tabindex="0" role="region" :aria-label="c.what + ', then'">{{ c.then }}</div>
                    </template>
                    <template v-if="c.kind !== 'removed'">
                        <p class="c3">Now</p>
                        <div class="issue-text" tabindex="0" role="region" :aria-label="c.what + ', now'">{{ c.now }}</div>
                    </template>
                </template>
            </div>
            <div v-if="answer.unsure.length" class="issue-one">
                <h3>What Reel cannot tell</h3>
                <ul class="c2">
                    <li v-for="(line, n) in answer.unsure" :key="n">{{ line }}</li>
                </ul>
            </div>
        </template>
    </section>
</template>
