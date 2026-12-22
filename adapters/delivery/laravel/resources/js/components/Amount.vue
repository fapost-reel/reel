<script setup lang="ts">
import { computed } from 'vue'
import { attempts, figure } from '../format'
import type { Sum } from '../types'
import NoData from './NoData.vue'

/** A sum with what it lacks: missing data is never shown as zero. */
const props = defineProps<{ sum: Sum; narrow?: boolean }>()

const lacking = computed(() => 'Reel has no number for ' + attempts(props.sum.missing))
const lacks = computed(() => (props.sum.missing > 0 ? ', ' + attempts(props.sum.missing) + ' no data' : ''))
const soFar = computed(() => (props.sum.running > 0 ? ' so far' : ''))
const whole = computed(() =>
    props.sum.value === null ? '' : figure(props.sum, props.sum.value) + soFar.value + lacks.value,
)
</script>

<!-- Nothing has finished and nothing runs: there is no number yet, and none is missing. -->
<template>
    <span class="amount">
        <template v-if="sum.value === null">
            <template v-if="sum.missing > 0"><NoData />{{ soFar }}</template>
            <span v-else-if="sum.running > 0" class="c3">not reported yet</span>
            <span v-else-if="sum.attempts > 0" class="c3">not applicable</span>
        </template>
        <span v-else-if="sum.missing > 0 && narrow" :title="whole">{{ figure(sum, sum.value) }} + ?</span>
        <template v-else>
            {{ figure(sum, sum.value) }}<span v-if="sum.estimated" class="c3"> estimated</span>{{ soFar }}<template v-if="sum.missing > 0">, {{ attempts(sum.missing) }} <NoData :why="lacking" /></template>
        </template>
    </span>
</template>
