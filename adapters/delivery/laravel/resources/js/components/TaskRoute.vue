<script setup lang="ts">
import { computed } from 'vue'
import { named, words } from '../format'
import { stagesOf } from '../queued'
import type { Routes } from '../types'
import Icon from './Icon.vue'

/** What a run of the chosen class would go through. */
const props = defineProps<{ routes: Routes; cls: string; depth?: string }>()

const stages = computed(() => stagesOf(props.routes, props.cls, props.depth))
</script>

<template>
    <aside class="task-route" aria-label="Route">
        <h2>Route {{ cls }}<template v-if="depth && depth !== 'full'">, {{ depth }}</template></h2>
        <p v-if="routes.error" class="tone-fail">{{ routes.error }}</p>
        <p v-else-if="!stages.length">No route for {{ cls }} in this project yet. The task can wait in the queue, but Reel cannot run it.</p>
        <ol v-else>
            <li v-for="stage in stages" :key="stage.name">
                <Icon name="pending" class="tone-quiet" />
                <div>
                    <b>{{ stage.name }}</b>
                    <span v-if="stage.writes" class="c2">writes {{ words(stage.writes) }}</span>
                    <span class="c3">{{ stage.executor.runtime === 'reel' ? 'Reel itself' : named(stage.executor) }}</span>
                </div>
            </li>
        </ol>
        <p class="c3">The brief cannot be changed once it is saved. A change is a new version.</p>
    </aside>
</template>
