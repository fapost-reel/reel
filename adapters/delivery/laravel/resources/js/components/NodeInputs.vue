<script setup lang="ts">
import { computed, ref } from 'vue'
import { useForge } from '../forge'
import { named, ran } from '../format'
import type { Node } from '../types'
import Artifact from './Artifact.vue'

const props = defineProps<{ node: Node; baseCommit: string }>()

// What cannot be shown says so without being asked.
const open = ref(new Set(props.node.inputs.filter((i) => i.error).map((i) => i.id)))
function toggle(id: string) {
    if (!open.value.delete(id)) open.value.add(id)
}
const forge = useForge()
const last = computed(() => props.node.attempts.at(-1))
</script>

<template>
    <dl class="pairs">
        <template v-for="input in node.inputs" :key="input.id">
            <dt>{{ forge.kind(input.kind) }}</dt>
            <dd>
                <code :title="input.digest">{{ input.digest.slice(0, 8) }}</code>
                <button type="button" class="btn ghost small" :aria-expanded="open.has(input.id)" @click="toggle(input.id)">
                    {{ open.has(input.id) ? 'Close' : 'Open' }}
                </button>
            </dd>
        </template>
        <template v-if="node.inputs.length === 0">
            <dt>Inputs</dt>
            <dd>none</dd>
        </template>
        <dt>Executor</dt>
        <dd>{{ named(node.executor) }}</dd>
        <dt>Ran</dt>
        <dd>
            <template v-if="last">{{ ran(last) }}, </template>
            instructions <code :title="node.instructionVersion">{{ node.instructionVersion.slice(0, 8) }}</code>
        </dd>
        <dt>Base commit</dt>
        <dd><code :title="baseCommit">{{ baseCommit.slice(0, 8) }}</code></dd>
    </dl>
    <template v-for="input in node.inputs" :key="input.id">
        <Artifact v-if="open.has(input.id)" :artifact="input" />
    </template>
</template>
