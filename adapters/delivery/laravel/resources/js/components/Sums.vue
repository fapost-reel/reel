<script setup lang="ts">
import { metricLabel } from '../format'
import type { Sum } from '../types'
import Amount from './Amount.vue'

defineProps<{ sums: Sum[] }>()
</script>

<template>
    <dl class="sums">
        <slot />
        <div v-for="sum in sums" :key="sum.metric" class="sum">
            <dt>{{ metricLabel(sum.metric) }}</dt>
            <dd><Amount :sum="sum" /></dd>
        </div>
    </dl>
</template>
