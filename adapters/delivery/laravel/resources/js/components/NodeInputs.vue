<script setup lang="ts">
import { computed, ref } from 'vue'
import { useForge } from '../forge'
import { named, ran } from '../format'
import type { Node } from '../types'
import Artifact from './Artifact.vue'
import Window from './Window.vue'

const props = defineProps<{ node: Node; baseCommit: string }>()

/** The one that is open in a window, "" for none. */
const open = ref('')
const shown = computed(() => props.node.inputs.find((i) => i.id === open.value))
const upper = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)
const forge = useForge()
const last = computed(() => props.node.attempts.at(-1))
</script>

<template>
    <dl class="pairs">
        <template v-for="input in node.inputs" :key="input.id">
            <dt class="input-name">{{ forge.kind(input.kind) }}</dt>
            <dd class="input-file">
                <code :title="input.digest">{{ input.digest.slice(0, 8) }}</code>
                <button type="button" class="btn outline small" aria-haspopup="dialog" :aria-label="'Open the ' + forge.kind(input.kind)" @click="open = input.id">Open</button>
                <span v-if="input.error" class="tone-fail">{{ input.gone ? 'the file is gone' : 'it cannot be shown' }}</span>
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
    <!-- In the body: the window of the stages holds what is fixed inside it. -->
    <Teleport to="body">
        <Window v-if="shown" wide :title="upper(forge.kind(shown.kind))" @close="open = ''"><Artifact :artifact="shown" /></Window>
    </Teleport>
</template>
