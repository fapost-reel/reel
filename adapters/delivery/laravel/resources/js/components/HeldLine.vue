<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import type { Held } from '../starts'

/** Why a task cannot be started by hand now, at the task. */
defineProps<{ held: Held; /** The project's address. */ at: string }>()
</script>

<template>
    <p class="held c2">
        <span class="held-why" :title="held.why">Cannot be run by hand now: {{ held.why }}</span>
        <Link v-if="held.run" :href="at + '/runs/' + held.run" draggable="false">Open the run</Link>
    </p>
</template>
