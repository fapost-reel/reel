<script setup lang="ts">
import { computed } from 'vue'
import { stagesOf } from '../queued'
import type { Routes } from '../types'

/** What a run would go through, for each class the agent may judge the task. */
const props = defineProps<{ routes: Routes; depth?: string }>()

const classes = computed(() =>
    props.routes.classes
        .map((c) => ({ class: c.class, stages: stagesOf(props.routes, c.class, props.depth).map((s) => s.name) }))
        .filter((c) => c.stages.length),
)
</script>

<template>
    <aside class="task-route" aria-label="Route">
        <h2>Route<template v-if="depth && depth !== 'full'">, {{ depth }}</template></h2>
        <p v-if="routes.error" class="tone-fail">{{ routes.error }}</p>
        <p v-else-if="!classes.length">No class has a route in this project yet. The task can wait in the queue, but Reel cannot run it.</p>
        <template v-else>
            <p>The agent judges the risk class first, and the class picks the route.</p>
            <ul>
                <li v-for="c in classes" :key="c.class">
                    <b>{{ c.class }}</b>{{ ' ' }}
                    <span class="c2">{{ c.stages.join(', ') }}</span>
                </li>
            </ul>
        </template>
        <p class="c3">The brief cannot be changed once it is saved. A change is a new version.</p>
    </aside>
</template>
