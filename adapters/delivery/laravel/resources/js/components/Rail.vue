<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import Icon from './Icon.vue'

defineProps<{ href?: string }>()
</script>

<template>
    <nav class="rail" aria-label="Sections">
        <span class="logo"><Icon name="logo" /><span class="sr">Reel</span></span>
        <Link v-if="href" class="rail-item on" :href="href" aria-label="Runs" title="Runs"><Icon name="runs" /></Link>
    </nav>
</template>
