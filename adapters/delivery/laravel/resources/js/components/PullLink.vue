<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { link } from '../knowledge'

/** A pull request by its number, as a link; nothing where its address cannot be opened. */
const props = defineProps<{ url: string }>()
const forge = useForge()
const words = computed(() => forge.value.sigil + props.url.split('/').at(-1) + ' on ' + forge.value.service)
</script>

<template>
    <!-- A card of the board is dragged by itself, not by its link. -->
    <a v-if="link(url)" :href="url" target="_blank" rel="noopener" draggable="false">{{ words }}</a>
</template>
