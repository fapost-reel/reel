<script setup lang="ts">
import type { Said } from '../status'
import Icon from './Icon.vue'

/** What a sent release has behind it and what is left. */
defineProps<{ way: { name: string; icon: Said['icon'] }[] }>()
</script>

<template>
    <ol class="rel-way" aria-label="The way of the release">
        <li v-for="stop in way" :key="stop.name" :class="{ c3: stop.icon === 'pending' }"><Icon :name="stop.icon" />{{ stop.name }}</li>
    </ol>
</template>
