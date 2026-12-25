<script setup lang="ts">
import { computed } from 'vue'
import { holdsThree } from '../gate'
import { stagesOf } from '../queued'
import type { Routes } from '../types'

/** What a run would go through, for each class the agent may judge the task. */
const props = defineProps<{ routes: Routes; depth?: string }>()

const classes = computed(() =>
    props.routes.classes
        .map((c) => {
            const stages = stagesOf(props.routes, c.class, props.depth)
            const texts = holdsThree(c.class, stages) ? 'the specification, the alternatives and the design' : 'the design'
            // The gate is no stage of an agent: it is where the person is asked.
            return { class: c.class, why: c.why, stages: stages.map((s) => (s.executor.runtime === 'person' ? 'your yes to ' + texts : s.name + (s.outside ? ' (outside Reel)' : ''))) }
        })
        .filter((c) => c.stages.length || c.why),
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
                    <span v-if="c.why" class="tone-fail">{{ c.why }}</span>
                    <span v-else class="c2">{{ c.stages.join(', ') }}</span>
                </li>
            </ul>
        </template>
        <p class="c3">The brief cannot be changed once it is saved. A change is a new version.</p>
    </aside>
</template>
