<script setup lang="ts">
import { useForge } from '../forge'
import type { PullLeft } from '../types'
import Icon from './Icon.vue'
import PullLink from './PullLink.vue'

/** A finished run whose pull request Reel stopped leading: why, and what the person can do. */
const props = defineProps<{ left: PullLeft; busy: boolean }>()
// The press names the end of the wait that was shown, so that it fits no later one.
const emit = defineEmits<{ again: [end: number] }>()

const forge = useForge()

function again() {
    if (!props.busy) emit('again', props.left.end)
}
</script>

<template>
    <section class="dock" aria-label="Waiting for you">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you</p>
        <p><b>Reel stopped waiting for its merge: {{ left.reason }}</b></p>
        <dl class="pairs">
            <dt>{{ forge.Request }}</dt>
            <dd v-if="left.url"><PullLink :url="left.url" /></dd>
            <dd v-else>Its address cannot be read.</dd>
        </dl>
        <p>{{ left.do }}</p>
        <div v-if="left.again" class="actions">
            <button type="button" class="btn primary" :disabled="busy" @click="again">Check again</button>
        </div>
    </section>
</template>
