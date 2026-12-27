<script setup lang="ts">
import type { Step } from '../release'
import Icon from './Icon.vue'

/** The four steps of a release, with the one it is at. */
defineProps<{ steps: Step[] }>()
</script>

<template>
    <ol class="rel-steps" aria-label="The steps of a release">
        <li v-for="(step, i) in steps" :key="step.name" :class="step.at" :aria-current="step.at === 'now' ? 'step' : undefined">
            <span class="rel-step"><Icon v-if="step.at === 'done'" name="completed" />{{ i + 1 }}. {{ step.name }}</span>
            <span class="c3">{{ step.said }}</span>
        </li>
    </ol>
</template>
