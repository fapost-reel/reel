<script setup lang="ts">
import type { Part } from '../journal'

/** A sentence of the journal: machine text in mono. Interpolated only, never markup. */
defineProps<{ parts: Part[] }>()
</script>

<template><template v-for="(part, i) in parts" :key="i"><code v-if="typeof part !== 'string'">{{ part.code }}</code><template v-else>{{ part }}</template></template></template>
