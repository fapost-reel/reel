<script setup lang="ts">
import type { Said } from '../status'
import Icon from './Icon.vue'

/** A status in its shape and, unless the words stand beside it already, in words. */
defineProps<{ said: Said; wordless?: boolean }>()
</script>

<template>
    <span class="status" :class="'tone-' + said.tone" :title="wordless ? said.label : undefined">
        <Icon :name="said.icon" />
        <span :class="{ sr: wordless }">{{ said.label }}</span>
    </span>
</template>
