<script setup lang="ts">
import { Link, router } from '@inertiajs/vue3'
import { ref, useId, watch } from 'vue'
import { useAction } from '../actions'
import type { Draft } from '../draft'
import { useReading } from '../reading'
import { issueTaskId } from '../taskId'
import type { IssueAnswer, Tracker } from '../types'
import TrackerConsent from './TrackerConsent.vue'

/**
 * Reads an issue of the team's tracker into the draft it is given. There is no form element: reading
 * spends tokens, so Enter must not start it, and nothing here starts a run.
 */
const props = defineProps<{ project: string; tracker: Tracker; draft: Draft }>()
const emit = defineEmits<{ filled: [] }>()

const uid = useId()
const address = (path: string) => '/projects/' + props.project + path
const { busy, refusal, post } = useAction()

const issue = ref('')
// What is shown of the reading is never a link.
const { reading, failed, read: ask, stop } = useReading()
/** What was read and waits to be told whether it may replace the form. */
const offer = ref<IssueAnswer | null>(null)
// Kept as the draft is: the page reloads by itself, and other people's text must not lose its warning.
const key = 'reel.new-task-issue.' + props.project
const summary = ref<string[] | null>(kept())
function kept(): string[] | null {
    try {
        const notes: unknown = JSON.parse(sessionStorage.getItem(key) ?? 'null')
        return Array.isArray(notes) ? notes.map(String) : null
    } catch {
        return null
    }
}
watch(summary, (notes) => {
    try {
        if (notes) sessionStorage.setItem(key, JSON.stringify(notes))
        else sessionStorage.removeItem(key)
    } catch {
        // Without storage it lasts as long as the page does.
    }
}, { flush: 'sync' })
const holds = () => !!(props.draft.title || props.draft.id || props.draft.goal)
watch(holds, (some) => {
    if (!some) summary.value = null
}, { immediate: true })

function fill(found: IssueAnswer) {
    Object.assign(props.draft, { title: found.title, id: issueTaskId(found.number, found.title), goal: found.goal, card: found.card })
    offer.value = null
    summary.value = found.notes
    emit('filled')
}

async function read() {
    const text = issue.value.trim()
    if (reading.value || !text) return
    offer.value = null
    const answer = await ask<IssueAnswer>(text.includes('://') ? 'the issue' : text, address('/tasks/issue'), { issue: text })
    if (!answer) return
    if (answer.state !== 'found') {
        failed.value = answer.message
        // The file changed, or nobody allowed it yet: it is shown as it stands now.
        if (answer.state === 'consent') router.reload({ only: ['tracker'] })
    } else if (holds()) {
        // Also what was typed while it was read.
        offer.value = answer
    } else {
        fill(answer)
    }
}

const allow = () => post(address('/tracker'), { digest: props.tracker.digest })
</script>

<template>
    <section class="issue-field" aria-label="From an issue">
        <p v-if="tracker.state === 'none'" class="c3">From an issue: {{ tracker.why }} The form works without it.</p>
        <p v-else-if="tracker.state === 'invalid' || tracker.state === 'off'" class="c3">From an issue: {{ tracker.why }}</p>
        <TrackerConsent v-else-if="tracker.state === 'consent'" :tracker="tracker" :busy="busy" :refusal="refusal" @allow="allow" />
        <div v-else class="form-field">
            <label :for="uid">From an issue</label>
            <div class="issue-row">
                <input :id="uid" v-model="issue" name="issue" type="text" class="field" placeholder="Number or link" autocomplete="off" spellcheck="false" :aria-describedby="uid + '-hint'" />
                <button type="button" class="btn" :disabled="!!reading || !issue.trim()" @click="read">Read issue</button>
                <button v-if="reading" type="button" class="btn ghost" @click="stop">Stop</button>
            </div>
            <p :id="uid + '-hint'" class="c3">Reading spends tokens. Enter does nothing here: press the button.</p>
            <p v-if="reading" class="c2" role="status">Reading {{ reading }}…</p>
            <p v-if="failed" class="field-error" role="alert">{{ failed }} <Link v-if="failed.includes('page Flow')" :href="address('/flow')">Open Flow</Link></p>
        </div>

        <div v-if="offer" class="banner quiet" role="status">
            <span class="banner-text">Read {{ offer.number }}. The form already holds something.</span>
            <button type="button" class="btn" @click="fill(offer)">Replace the form</button>
            <button type="button" class="btn ghost" @click="offer = null">Keep mine</button>
        </div>
        <div v-if="summary" class="banner quiet" role="status">
            <div class="banner-text">
                <p><b>Other people wrote this. Read all of it before you start.</b></p>
                <p v-for="note in summary" :key="note">{{ note }}</p>
            </div>
        </div>
    </section>
</template>
