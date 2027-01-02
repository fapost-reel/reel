<script setup lang="ts">
import { computed } from 'vue'
import type { Limit } from '../connect'
import Icon from './Icon.vue'

/**
 * What of Reel's work will not go in the folder, before a person decides on it. It warns and bars nothing. What could
 * not be learned is said too: where nothing is said, all is well.
 */
const props = defineProps<{ limits: Limit[]; /** The service that is being asked, as a person calls it. */ asking: string }>()

const title = computed(() => (props.limits.some((l) => !l.unknown) ? 'Will not work here' : 'May not work here'))
/** The even parts are words, the odd ones stand between backticks. */
const parts = (text: string) => text.split('`')
</script>

<template>
    <section v-if="limits.length || asking" :aria-label="title">
        <h2 class="queue-head">{{ title }} <span v-if="limits.length" class="c3">{{ limits.length }}</span><span v-if="asking" class="c2 queue-note" role="status">Asking {{ asking }}</span></h2>
        <ul v-if="limits.length">
            <li v-for="(l, at) in limits" :key="at" class="cn-row">
                <p><Icon :name="l.unknown ? 'unknown' : 'cancelled'" :class="l.unknown ? 'tone-unknown' : 'tone-plain'" /> {{ l.what }}<span v-if="l.unknown" class="c3">: not known</span></p>
                <div>
                    <p>{{ l.why }}</p>
                    <p v-if="l.way" class="c2"><template v-for="(part, i) in parts(l.way)" :key="i"><code v-if="i % 2">{{ part }}</code><template v-else>{{ part }}</template></template></p>
                </div>
            </li>
        </ul>
    </section>
</template>
