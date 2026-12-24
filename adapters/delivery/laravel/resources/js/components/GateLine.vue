<script setup lang="ts">
import { jumpTo } from '../gate'
import Icon from './Icon.vue'

/** The one line at the bottom while a gate is decided in the page: it says so and leads there. */
defineProps<{ documents: number }>()
</script>

<template>
    <section class="gate-line" aria-label="Waiting for you">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for you</p>
        <p class="gate-line-text">{{ documents > 1 ? 'Read the three documents, then decide.' : 'Read the design, then decide.' }}</p>
        <button type="button" class="btn" @click="jumpTo('decision')">Go to the decision</button>
    </section>
</template>
