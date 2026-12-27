<script setup lang="ts">
import { useForge } from '../forge'
import { duration, moment } from '../format'
import { outsideStatus } from '../status'
import { duration as lasted } from '../timeline'
import type { Outside, Review } from '../types'
import Status from './Status.vue'

/** A stage that people carry out outside Reel: how long it waits, and the word that ends it. */
defineProps<{ stage: Outside; review?: Review | null; clock: number; busy: boolean }>()
defineEmits<{ end: [data: Record<string, unknown>] }>()
const forge = useForge()
</script>

<template>
    <section class="node" aria-label="Stage outside Reel">
        <div class="node-head">
            <h2>{{ stage.name }}</h2>
            <Status :said="outsideStatus(stage)" />
        </div>
        <p class="c2">This stage happens outside Reel, once the run has opened its {{ forge.request }}.</p>
        <dl v-if="stage.span" class="pairs">
            <dt>Since</dt>
            <dd>{{ moment(stage.span.from) }}</dd>
            <dt>{{ stage.span.open ? 'Waits for' : 'Lasted' }}</dt>
            <dd>{{ duration(lasted(stage.span, clock) ?? 0) }}</dd>
            <template v-if="stage.span.open">
                <dt>Ends</dt>
                <dd v-if="stage.signal === 'approved' && !stage.stuck">when the {{ forge.request }} is approved, or when you say that it is over</dd>
                <dd v-else>when you say that it is over</dd>
            </template>
        </dl>
        <p v-if="stage.span?.open && stage.stuck === 'over'">The {{ forge.request }} is over, and Reel read no approval of it.</p>
        <p v-else-if="stage.span?.open && stage.stuck">Reel does not see an approval any more: {{ review?.unread }}</p>
        <div v-if="stage.span?.open" class="actions">
            <button type="button" class="btn" :disabled="busy" @click="$emit('end', { wait: stage.wait })">End the wait</button>
        </div>
    </section>
</template>
