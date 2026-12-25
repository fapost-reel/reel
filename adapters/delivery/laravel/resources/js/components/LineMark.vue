<script setup lang="ts">
/** Beside the title of every window of next, so that it is not taken for the Reel that carries the work. */
import { nextLine } from '../line'

const line = nextLine()
</script>

<template>
    <span v-if="line" class="line-mark"><b>Next</b>{{ line.commit && ' ' + line.commit }}</span>
</template>
