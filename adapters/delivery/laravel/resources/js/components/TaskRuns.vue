<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { age, moment } from '../format'
import { runExecution } from '../status'
import type { TaskRun } from '../types'
import NoData from './NoData.vue'
import Status from './Status.vue'

/** Every run of a task, on the page of one: the list beside it has a row for the task, not for each. */
// current is the run that is open, address the runs' own, to which an id is added.
defineProps<{ runs: TaskRun[]; current: string; address: string; now: string }>()
</script>

<template>
    <details v-if="runs.length > 1" class="task-runs">
        <summary>{{ runs.length }} runs</summary>
        <ul>
            <li v-for="run in runs" :key="run.id">
                <Status :said="runExecution(run.asksMerge || run.pullLeft?.waits ? 'waiting' : run.status, run.need)" />
                <span class="c3">{{ age(run.createdAt, Date.parse(now)) }}</span>
                <span v-if="run.id === current">this one</span>
                <Link v-else :href="address + run.id">Open the run of {{ moment(run.createdAt) }}</Link>
                <!-- The engine gives the need itself as the reason when it has no more to say. -->
                <span v-if="run.reason && run.reason !== run.need" class="c2">{{ run.reason }}</span>
                <span v-else-if="run.need === 'unknown'" class="c2">Why it stopped: <NoData why="The record does not say why." /></span>
            </li>
        </ul>
    </details>
</template>
