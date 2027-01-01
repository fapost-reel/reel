<script setup lang="ts">
import { trustBar, useUntrusted } from '../trust'
import { computed, watch } from 'vue'
import { useForge } from '../forge'
import { useStart } from '../start'
import { useSwitching } from '../switching'
import type { Run, Waiting } from '../types'
import ChooseAccount from './ChooseAccount.vue'
import Window from './Window.vue'

/** What sets a run going again, beside what the run is: a paused one resumes, and a task whose run ended without its work starts anew. */
const props = defineProps<{ project: string; run: Run; waiting: Waiting | null; again: boolean; busy: boolean }>()
const emit = defineEmits<{ act: [path: string, data: Record<string, unknown>]; refused: [] }>()

const paused = computed(() => (props.run.status === 'waiting' && props.waiting?.need === 'paused' && !props.run.cancelling ? props.waiting : null))
/** A pause asked for behind the question the run stops at. */
const asked = computed(() => props.run.status === 'waiting' && !paused.value && !!props.run.pause && !props.run.pause.honoured && !props.run.cancelling)

const { busy: beginning, refusal, logins, start, choose } = useStart((path) => '/projects/' + props.project + path, { refused: () => emit('refused') })
const { switching } = useSwitching()
const forge = useForge()
watch(
    () => props.run.id,
    () => {
        logins.value = []
        refusal.value = ''
    },
)

const untrusted = useUntrusted()
</script>

<template>
    <button v-if="paused" type="button" class="btn primary" :disabled="busy" @click="emit('act', 'resume', { node: paused.node, stop: paused.stop })">Resume</button>
    <template v-else-if="asked">
        <span class="c2" role="status">Pauses after your answer.</span>
        <button type="button" class="btn" :disabled="busy" @click="emit('act', 'resume', {})">Take the pause back</button>
    </template>
    <template v-else-if="again">
        <button type="button" class="btn primary" :disabled="beginning || switching?.phase === 'waiting' || !!untrusted" :aria-describedby="untrusted ? trustBar : undefined" @click="start(run.task)">Run again</button>
        <span v-if="beginning" class="c2" role="status">Starting. Reel asks git and {{ forge.service }} first, which takes a few seconds.</span>
        <p v-if="refusal && !logins.length" class="run-reason tone-fail" role="alert">{{ refusal }}</p>
        <Window v-if="logins.length" title="Choose an account" @close="logins = []">
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <ChooseAccount :logins="logins" :busy="beginning" @choose="choose" />
        </Window>
    </template>
</template>
