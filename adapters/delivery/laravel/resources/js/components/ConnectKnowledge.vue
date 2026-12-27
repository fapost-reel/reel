<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Plan, Reading } from '../connect'
import { money } from '../format'
import type { Said } from '../status'
import NoData from './NoData.vue'
import Status from './Status.vue'
import '../../css/knowledge.css'

/**
 * What an agent proposed, and a decision on each document. The parent makes a new one of this for
 * every answer it is shown, so no decision outlives its text. An agent's words are interpolated
 * only, never markup.
 */
const props = defineProps<{ plan: Plan; reading: Reading; moved: boolean; refusal: string; busy: boolean; unavailable: string
    /** The parent's, so that a look at the plan and back keeps what was answered. */
    decided: Map<string, boolean> }>()
const emit = defineEmits<{ connect: [decisions: { path: string; digest: string; accept: boolean }[]]; discuss: []; changes: [] }>()

const titles: Record<string, string> = {
    '.ai/knowledge/GLOSSARY.md': 'Glossary',
    '.ai/knowledge/ARCHITECTURE.md': 'Architecture',
    '.ai/knowledge/RULES.md': 'Rules and Invariants',
}
const current = ref(props.reading.documents[0]!.path)
/** On a narrow screen the list and the document take turns. */
const opened = ref(false)
const open = computed(() => props.reading.documents.find((d) => d.path === current.value)!)
const left = computed(() => props.reading.documents.filter((d) => !props.decided.has(d.path)).length)
const short = (hash: string) => hash.slice(0, 7)

function said(path: string): Said {
    const accept = props.decided.get(path)
    if (accept === undefined) return { label: 'Not decided', tone: 'wait', icon: 'waiting' }
    return accept ? { label: 'Accept', tone: 'plain', icon: 'accepted' } : { label: 'Leave out', tone: 'plain', icon: 'rejected' }
}
function show(path: string) {
    current.value = path
    opened.value = true
}
function connect() {
    if (left.value) return
    emit('connect', props.reading.documents.map((d) => ({ path: d.path, digest: d.digest, accept: props.decided.get(d.path)! })))
}
</script>

<template>
    <div class="content">
        <div class="know" :class="{ reading: opened }">
            <div class="know-top cn-lead">
                <p v-if="moved" class="banner unsure" role="alert">The plan changed since you saw it. Nothing was changed. Decide anew.</p>
                <h2>What the agent proposes</h2>
                <p>It says it read {{ reading.read }} of {{ reading.files }} files at <code>{{ short(reading.commit) }}</code>. Only what you accept goes into the commit; an empty form takes the place of the rest.</p>
                <p v-if="reading.commit !== plan.base"><code>{{ plan.on }}</code> moved on since: the commit is made from <code>{{ short(plan.base) }}</code>.</p>
                <p v-if="reading.notRead.length"><b>Not read:</b> <span class="c2">{{ reading.notRead.join('; ') }}</span></p>
                <p v-if="reading.unsure.length"><b>Not sure:</b> <span class="c2">{{ reading.unsure.join('; ') }}</span></p>
                <p class="c3">{{ Math.round(reading.seconds / 60) }} min. Cost: <template v-if="reading.priced">{{ money(reading.usd) }} estimated, by Claude Code at list prices.</template><NoData v-else why="Claude Code said nothing of the cost" /></p>
                <p><button type="button" class="cn-link" @click="emit('changes')">What changes</button></p>
            </div>
            <div class="know-list">
                <section aria-label="Documents">
                    <h2>Documents <span class="c3">{{ reading.documents.length }}</span></h2>
                    <div v-for="d in reading.documents" :key="d.path" class="know-row" :class="{ current: d.path === current }">
                        <button type="button" class="know-item" :aria-current="d.path === current || undefined" @click="show(d.path)">
                            <b>{{ titles[d.path] }}</b>
                            <span class="c2"><code>{{ d.path.split('/').pop() }}</code></span>
                        </button>
                        <Status :said="said(d.path)" />
                    </div>
                </section>
            </div>
            <article class="know-doc">
                <button type="button" class="btn know-back" @click="opened = false">Back to the list</button>
                <header class="know-head">
                    <h2>{{ titles[open.path] }}</h2>
                    <p class="know-kind"><code class="c2">{{ open.path }}</code></p>
                </header>
                <p class="know-note c2">Every stage of every task is given this document whole.</p>
                <section class="know-text">
                    <h3>The document, word for word <span class="c3">{{ open.text.split('\n').length - 1 }} lines</span></h3>
                    <pre :key="open.path" class="cn-text" tabindex="0">{{ open.text }}</pre>
                </section>
            </article>
        </div>
    </div>
    <div class="cn-bar cn-verdict" :class="{ list: !opened }">
        <div class="actions">
            <button type="button" class="btn cn-say" :aria-pressed="decided.get(current) === true" :disabled="busy" @click="decided.set(current, true)">Accept</button>
            <button type="button" class="btn cn-say" :aria-pressed="decided.get(current) === false" :disabled="busy" @click="decided.set(current, false)">Leave out</button>
            <button type="button" class="btn" :disabled="busy || !!unavailable" @click="emit('discuss')">Discuss</button>
        </div>
        <div class="actions">
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <p v-if="unavailable" class="c3">{{ unavailable }}</p>
            <span class="c2" role="status">{{ busy ? 'Making the commit' : left ? `${left} of ${reading.documents.length} ${left === 1 ? 'is' : 'are'} not decided` : '' }}</span>
            <button type="button" class="btn primary" :disabled="busy || left > 0" @click="connect">{{ busy ? 'Connecting' : 'Connect' }}</button>
        </div>
    </div>
</template>
