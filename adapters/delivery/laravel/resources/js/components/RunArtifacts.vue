<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { documentNames } from '../gate'
import type { DocumentKind, Gate, Node, Stage } from '../types'
import Artifact from './Artifact.vue'
import Design from './Design.vue'
import Icon from './Icon.vue'

/** What the run has to read: a list on the left, and what is chosen in it beside. */
const props = defineProps<{ stages: Stage[]; node: Node | null; gate?: Gate | null; gateKey: string; others: { item: string; name: string; asks?: boolean }[] }>()
/** 'node' is what the node of the page made, 'file:' and an id what it was given; a document of the gate is named by its kind. */
const item = defineModel<string>({ required: true })
const emit = defineEmits<{ node: [id: string] }>()
const forge = useForge()

const documents = computed(() => props.gate?.documents ?? [])
/** One file: what a node made, or, with a file, what was given to it. */
interface Entry { node: string; file: string; name: string; round: string }
const upper = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)
/** Every file of the run in the order of its route. */
const stages = computed(() =>
    props.stages
        .map((s) => ({
            stage: s.name,
            files: s.nodes.flatMap((n, i): Entry[] => {
                const round = s.nodes.length > 1 ? 'round ' + (i + 1) : ''
                const entry = (kind: string, file = '') => ({ node: n.id, file, name: upper(forge.value.kind(kind)), round })
                return [...(n.given ?? []).filter((g) => g.kind !== 'brief').map((g) => entry(g.kind, g.id)), ...(n.wrote ? [entry(n.wrote)] : [])]
            }),
        }))
        .filter((s) => s.files.length),
)
/** The task as it was given, before any stage. */
const briefs = computed(() =>
    props.stages.flatMap((s) => s.nodes.flatMap((n) => (n.given ?? []).filter((g) => g.kind === 'brief').map((g): Entry => ({ node: n.id, file: g.id, name: 'Brief', round: '' })))),
)
const place = (e: Entry) => (e.file ? 'file:' + e.file : 'node')
function pick(e: Entry) {
    item.value = place(e)
    if (props.node?.id !== e.node) emit('node', e.node)
}
const on = (e: Entry) => item.value === place(e) && props.node?.id === e.node
/** The file to read, null while it is on its way. */
const read = computed(() => (item.value === 'node' ? props.node?.output : props.node?.inputs.find((a) => 'file:' + a.id === item.value)) ?? null)
const shown = computed(() => documents.value.find((d) => d.kind === item.value)?.kind)
</script>

<template>
    <div class="arts">
        <nav class="arts-list" aria-label="Artifacts">
            <details v-if="documents.length" class="arts-branch" open>
                <summary><Icon name="chevron" />Read before you decide</summary>
                <ul>
                    <li v-for="d in documents" :key="d.kind">
                        <button type="button" class="arts-item" :aria-pressed="item === d.kind" @click="item = d.kind">{{ documentNames[d.kind as DocumentKind] }}</button>
                    </li>
                </ul>
            </details>
            <details v-if="others.length || briefs.length" class="arts-branch" open>
                <summary><Icon name="chevron" />About the task</summary>
                <ul>
                    <li v-for="e in briefs" :key="e.file">
                        <button type="button" class="arts-item" :aria-pressed="on(e)" @click="pick(e)">{{ e.name }}</button>
                    </li>
                    <li v-for="o in others" :key="o.item">
                        <button type="button" class="arts-item" :class="{ asks: o.asks }" :aria-label="o.asks ? o.name + ', waits for you' : undefined" :aria-pressed="item === o.item" @click="item = o.item"><Icon v-if="o.asks" name="waiting" />{{ o.name }}</button>
                    </li>
                </ul>
            </details>
            <details class="arts-branch" open>
                <summary><Icon name="chevron" />Made by the stages</summary>
                <ul v-if="stages.length">
                    <li v-for="s in stages" :key="s.stage">
                        <button v-if="s.files.length === 1" type="button" class="arts-item" :aria-pressed="on(s.files[0])" @click="pick(s.files[0])">
                            {{ s.files[0].name }} <span class="c3">{{ [s.stage, s.files[0].round].filter(Boolean).join(', ') }}</span>
                        </button>
                        <!-- A stage with more than one file is a branch of its own. -->
                        <details v-else class="arts-branch" open>
                            <summary><Icon name="chevron" />{{ s.stage }}</summary>
                            <ul>
                                <li v-for="e in s.files" :key="e.node + e.file">
                                    <button type="button" class="arts-item" :aria-pressed="on(e)" @click="pick(e)">{{ e.name }} <span class="c3">{{ e.round }}</span></button>
                                </li>
                            </ul>
                        </details>
                    </li>
                </ul>
                <p v-else class="c3 arts-none">Nothing yet.</p>
            </details>
        </nav>
        <div class="arts-text">
            <!-- Hidden, never taken away: what was opened stays open. -->
            <Design v-if="gate" v-show="shown" :key="gateKey" :gate="gate" :shown="shown ?? 'design'" />
            <div v-if="item === 'node' || item.startsWith('file:')" class="arts-made">
                <Artifact v-if="read" :key="read.id" :artifact="read" />
                <p v-else class="c2">Choose what to read.</p>
            </div>
            <slot :item="item" />
        </div>
    </div>
</template>
