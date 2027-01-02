<script setup lang="ts">
import { onBeforeUnmount, ref, useId } from 'vue'
import { tell } from '../actions'
import { trustState } from '../trust'
import type { Trust } from '../types'

/** The question whether the person trusts a project. Nothing is chosen beforehand. */
const props = defineProps<{ project?: string; path: string; address?: string | null; trust: Trust }>()
const emit = defineEmits<{ answered: [yes: boolean] }>()

const title = useId()
const what = useId()
const busy = ref(false)
const refusal = ref('')
const gone = new AbortController()
onBeforeUnmount(() => gone.abort())

async function answer(yes: boolean) {
    if (busy.value) return
    busy.value = true
    refusal.value = ''
    try {
        const got = await tell<{ error: string }>('/trust', gone.signal, { project: props.project ?? '', path: props.path, yes })
        if (got.error) refusal.value = got.error
        else emit('answered', yes)
    } catch {
        if (!gone.signal.aborted) refusal.value = 'Reel does not answer; nothing is known to have changed.'
    } finally {
        busy.value = false
    }
}
</script>

<template>
    <div class="trust-ask" role="group" :aria-labelledby="title">
        <p class="trust-title"><b :id="title">Do you trust this project?</b> <span class="c3">{{ trustState(trust) }}</span></p>
        <dl class="trust-of">
            <dt class="c3">Folder</dt>
            <dd>{{ path }}</dd>
            <dt class="c3">Repository</dt>
            <dd>{{ address === '' ? 'No origin' : address ?? 'no data: Reel cannot tell which address git uses' }}</dd>
        </dl>
        <p :id="what">Reel will run this project's scripts and follow its instructions.</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <div class="actions">
            <button type="button" class="btn" :disabled="busy" :aria-describedby="what" @click="answer(true)">Yes, I trust it</button>
            <button v-if="trust !== 'no'" type="button" class="btn" :disabled="busy" @click="answer(false)">No</button>
        </div>
    </div>
</template>

<style scoped>
.trust-ask { line-height: 1.4; }
.trust-ask > p { margin: 0 0 8px; }
.trust-title { margin: 0 0 8px; }
.trust-of { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 12px; margin: 0 0 8px; }
.trust-of dd { margin: 0; overflow-wrap: anywhere; }
</style>
