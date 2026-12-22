<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { named } from '../format'
import { execution } from '../status'
import type { Node, Stage } from '../types'
import Artifact from './Artifact.vue'
import NodeAttempts from './NodeAttempts.vue'
import NodeInputs from './NodeInputs.vue'
import Status from './Status.vue'

/** A node, or a stage that was not started. */
const props = defineProps<{ node: Node | null; stage?: Stage; baseCommit: string }>()

const tabs = ['Inputs', 'Output', 'Attempts'] as const
type Tab = (typeof tabs)[number]
const chosen = ref<Tab>()
watch(
    () => props.node?.id,
    () => (chosen.value = undefined),
)
// Without a choice: what the node made, or how it is getting on.
const tab = computed<Tab>(() => chosen.value ?? (props.node?.output ? 'Output' : 'Attempts'))
</script>

<template>
    <section class="node" aria-label="Node">
        <template v-if="stage">
            <h2><Status :said="execution('pending')" wordless />{{ stage.name }} has not started</h2>
            <dl class="pairs">
                <dt>Reads</dt>
                <dd>{{ stage.reads.join(', ') || 'nothing' }}</dd>
                <dt>Writes</dt>
                <dd>{{ stage.writes }}</dd>
                <dt>Executor</dt>
                <dd>{{ named(stage.executor) }}</dd>
            </dl>
        </template>
        <template v-else-if="node">
            <div class="node-head">
                <h2>{{ node.stage }}</h2>
                <Status :said="execution(node.status)" />
                <div class="seg" role="group" aria-label="Show">
                    <button v-for="t in tabs" :key="t" type="button" :aria-pressed="tab === t" @click="chosen = t">{{ t }}</button>
                </div>
            </div>
            <NodeInputs v-if="tab === 'Inputs'" :key="node.id" :node="node" :base-commit="baseCommit" />
            <template v-else-if="tab === 'Output'">
                <Artifact v-if="node.output" :artifact="node.output" />
                <p v-else-if="node.status === 'running'" class="c2">The output appears when the attempt is finished.</p>
                <p v-else class="c2">No output.</p>
            </template>
            <NodeAttempts v-else :node="node" />
        </template>
        <p v-else class="c2">No node yet.</p>
    </section>
</template>
