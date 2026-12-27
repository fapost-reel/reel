<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { ask, tell } from '../actions'

/**
 * The panel of a fault report. Reel computes a draft of closed fields, the person reads it, edits it
 * and opens the link themself: nothing here sends anything. The text lives in this tab alone.
 */
const props = defineProps<{ project?: string; node?: string; /** It stands in a window of its own, which is there only while it is open. */ alone?: boolean }>()
const field = useId()

interface Draft { text: string; empty: string }
interface Checked { seq: number; title: string; warnings: string[]; link: string }

/** How long the person stops typing before the text is checked; the link stays hidden meanwhile. */
const quiet = 250

const open = ref(false)
const loading = ref(false)
const unread = ref('')
const draft = ref<Draft | null>(null)
const text = ref('')
const seq = ref(0)
const answer = ref<{ seq: number; text: string; checked: Checked } | null>(null)
const failed = ref(false)
const copied = ref<'' | 'copied' | 'refused'>('')
let timer: ReturnType<typeof setTimeout> | undefined
let controller: AbortController | undefined

const base = () => (props.project ? '/projects/' + props.project : '') + '/report'

async function show() {
    open.value = true
    if (draft.value) return
    loading.value = true
    unread.value = ''
    try {
        draft.value = await ask<Draft>(base() + (props.node ? '?node=' + encodeURIComponent(props.node) : ''))
        text.value = draft.value.text
    } catch {
        unread.value = 'Reel could not make the report. Nothing was sent.'
    } finally {
        loading.value = false
    }
}

function close() {
    open.value = false
    draft.value = null
    // Emptied, so that the same draft counts as new text when the panel is opened again, and is checked.
    text.value = ''
    answer.value = null
    unread.value = ''
    copied.value = ''
    seq.value++
    clearTimeout(timer)
    controller?.abort()
}
onBeforeUnmount(close)

// Every request carries a number and the text it was asked for; only the answer to the latest one,
// for the text that stands in the field now, shows a link.
watch(text, (now) => {
    if (!draft.value) return
    const mine = ++seq.value
    failed.value = false
    copied.value = ''
    clearTimeout(timer)
    controller?.abort()
    timer = setTimeout(async () => {
        controller = new AbortController()
        try {
            const checked = await tell<Checked>(base() + '/check', controller.signal, { seq: mine, node: props.node ?? '', text: now })
            if (mine === seq.value) answer.value = { seq: mine, text: now, checked }
        } catch {
            if (mine === seq.value) failed.value = true
        }
    }, quiet)
})

/** The answer to the text that stands there now, and to no older one. */
const current = computed(() => (answer.value && answer.value.seq === seq.value && answer.value.text === text.value ? answer.value.checked : null))
const warnings = computed(() => current.value?.warnings ?? [])
const tooLong = computed(() => !!current.value && current.value.link === '')

if (props.alone) void show()

async function copy() {
    try {
        await navigator.clipboard.writeText(text.value)
        copied.value = 'copied'
    } catch {
        copied.value = 'refused'
    }
}
</script>

<template>
    <div class="fault-report">
        <button v-if="!open" type="button" class="btn" @click="show">Report a fault</button>
        <section v-else aria-label="Fault report">
            <h3 v-if="!alone">Report a fault</h3>
            <p class="c2">
                This is everything the report says: Reel's version, the system and, for a stage, its name, its runtime and the kind of its error. Read it, change it, and
                open the issue yourself: anybody can read it there. Reel sends nothing.
            </p>
            <p v-if="loading" class="c2" role="status">Making the report…</p>
            <template v-else-if="unread">
                <p class="tone-fail" role="alert">{{ unread }}</p>
                <div class="actions">
                    <button type="button" class="btn" @click="show">Try again</button>
                    <button v-if="!alone" type="button" class="btn ghost" @click="close">Close</button>
                </div>
            </template>
            <template v-else-if="draft">
                <label :for="field" class="c2">Report</label>
                <textarea :id="field" v-model="text" class="field" rows="10" spellcheck="false"></textarea>
                <ul v-if="warnings.length" class="tone-wait" role="status">
                    <li v-for="warning in warnings" :key="warning">{{ warning }} Look at it again before you open the issue.</li>
                </ul>
                <p v-if="failed" class="tone-fail" role="alert">Could not check the text; read it yourself.</p>
                <p v-else-if="!current" class="c2" role="status">Checking the text…</p>
                <p v-else class="c2">The issue's title: {{ current.title }}</p>
                <p v-if="tooLong" class="c2" role="status">The text is too long for a link. Copy it, and paste it into an empty issue.</p>
                <div class="actions">
                    <a v-if="current && current.link" class="btn open" :href="current.link" target="_blank" rel="noopener noreferrer">Open on GitHub</a>
                    <template v-if="failed || tooLong">
                        <button type="button" class="btn" @click="copy">Copy</button>
                        <a class="btn" :href="draft.empty" target="_blank" rel="noopener noreferrer">Open an empty issue</a>
                    </template>
                    <button v-if="!alone" type="button" class="btn ghost" @click="close">Close</button>
                    <span v-if="copied === 'copied'" role="status">Copied</span>
                    <span v-else-if="copied === 'refused'" role="status" class="tone-fail">The browser did not let Reel copy. Select the text and press ⌘C.</span>
                </div>
            </template>
        </section>
    </div>
</template>
