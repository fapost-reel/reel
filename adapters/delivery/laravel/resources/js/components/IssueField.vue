<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { tell, useAction } from '../actions'
import type { Draft } from '../draft'
import { issueTaskId } from '../taskId'
import type { IssueAnswer, Tracker } from '../types'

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
/** What is shown of the reading that goes, "" when none does: never a link. */
const reading = ref('')
const failed = ref('')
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
// The daemon ends the reading when the request goes. A browser may keep a page it left, with its
// requests, for the way back, so leaving ends it too.
let asking: AbortController | undefined
const stop = () => asking?.abort()
onMounted(() => window.addEventListener('pagehide', stop))
onBeforeUnmount(() => {
    window.removeEventListener('pagehide', stop)
    stop()
})

const holds = () => !!(props.draft.title || props.draft.id || props.draft.goal)
watch(holds, (some) => {
    if (!some) summary.value = null
}, { immediate: true })

function fill(found: IssueAnswer) {
    Object.assign(props.draft, { title: found.title, id: issueTaskId(found.number, found.title), goal: found.goal })
    offer.value = null
    summary.value = found.notes
    emit('filled')
}

async function read() {
    const text = issue.value.trim()
    if (reading.value || !text) return
    reading.value = text.includes('://') ? 'the issue' : text
    failed.value = ''
    offer.value = null
    const { signal } = (asking = new AbortController())
    try {
        const answer = await tell<IssueAnswer>(address('/tasks/issue'), signal, { issue: text })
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
    } catch (error) {
        if (signal.aborted) return
        failed.value = error instanceof TypeError
            ? 'Reel does not answer. Check that it runs, then read the issue again.'
            : 'The issue could not be asked for. Reload the page, then try again.'
    } finally {
        reading.value = ''
    }
}

const allow = () => post(address('/tracker'), { digest: props.tracker.digest })
// A word with a blank or a quote is quoted, so that the words of the command cannot be misread.
const command = computed(() => props.tracker.command.map((word) => (/^[^\s"']+$/.test(word) ? word : JSON.stringify(word))).join(' '))
const listed = (list: string[]) => list.join(', ') || 'none'
</script>

<template>
    <section class="issue-field" aria-label="From an issue">
        <p v-if="tracker.state === 'none'" class="c3">From an issue: {{ tracker.why }} The form works without it.</p>
        <p v-else-if="tracker.state === 'invalid' || tracker.state === 'off'" class="c3">From an issue: {{ tracker.why }}</p>
        <template v-else-if="tracker.state === 'consent'">
            <p>Reel would start this program on your computer to read issues</p>
            <p class="issue-command">{{ command }}</p>
            <ul class="c2">
                <li>Tools: {{ listed(tracker.tools) }}</li>
                <li>Hosts: {{ listed(tracker.hosts) }}</li>
                <li>Files it reads: {{ listed(tracker.reads) }}</li>
            </ul>
            <p class="c3">These files are read only, so a login that renews itself does not work.</p>
            <p v-if="refusal" class="field-error" role="alert">{{ refusal }}</p>
            <button type="button" class="btn" :disabled="busy" @click="allow">Allow</button>
        </template>
        <div v-else class="form-field">
            <label :for="uid">From an issue</label>
            <div class="issue-row">
                <input :id="uid" v-model="issue" name="issue" type="text" class="field" placeholder="Number or link" autocomplete="off" spellcheck="false" :aria-describedby="uid + '-hint'" />
                <button type="button" class="btn" :disabled="!!reading || !issue.trim()" @click="read">Read issue</button>
                <button v-if="reading" type="button" class="btn ghost" @click="stop">Stop</button>
            </div>
            <p :id="uid + '-hint'" class="c3">Reading spends tokens. Enter does nothing here: press the button.</p>
            <p v-if="reading" class="c2" role="status">Reading {{ reading }}…</p>
            <p v-if="failed" class="field-error" role="alert">{{ failed }}</p>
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
