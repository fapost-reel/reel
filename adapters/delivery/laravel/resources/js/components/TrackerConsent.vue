<script setup lang="ts">
import { computed } from 'vue'
import type { Tracker } from '../types'

/** What Reel would start to read issues, for the person to allow. */
const props = defineProps<{ tracker: Tracker; busy: boolean; refusal?: string }>()
defineEmits<{ allow: [] }>()

// A word with a blank or a quote is quoted, so that the words of the command cannot be misread.
const command = computed(() => props.tracker.command.map((word) => (/^[^\s"']+$/.test(word) ? word : JSON.stringify(word))).join(' '))
const listed = (list: string[]) => list.join(', ') || 'none'
</script>

<template>
    <p>Reel would start this program on your computer to read issues</p>
    <p class="issue-command">{{ command }}</p>
    <ul class="c2">
        <li>Tools: {{ listed(tracker.tools) }}</li>
        <li>Hosts: {{ listed(tracker.hosts) }}</li>
        <li>Files it reads: {{ listed(tracker.reads) }}</li>
    </ul>
    <p class="c3">These files are read only, so a login that renews itself does not work.</p>
    <p v-if="refusal" class="field-error" role="alert">{{ refusal }}</p>
    <button type="button" class="btn" :disabled="busy" @click="$emit('allow')">Allow</button>
</template>
