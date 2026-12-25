<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { age } from '../format'
import { mark } from '../scripts'
import { runExecution } from '../status'
import type { Project, RunEntry } from '../types'
import Status from './Status.vue'

const props = defineProps<{ project: Project; runs: RunEntry[]; current?: string; now: string }>()

// The strip is a picture of the stages; its words say the same.
const strip = (run: RunEntry) => run.strip.map((s, i) => 'stage ' + (i + 1) + ' ' + (s || 'not started')).join(', ')
const old = (run: RunEntry) => age(run.createdAt, Date.parse(props.now))
</script>

<template>
    <nav class="runs" aria-label="Runs">
        <p v-if="runs.length === 0" class="c3 runs-none">No runs yet. <Link class="nowrap" :href="'/projects/' + project.id + '/queue'">Open the queue</Link></p>
        <ul v-else>
            <li v-for="run in runs" :key="run.id">
                <Link
                    class="run-item"
                    :href="'/projects/' + project.id + '/runs/' + run.id"
                    :aria-current="run.id === current ? 'page' : undefined"
                >
                    <Status :said="runExecution(run.asksMerge ? 'waiting' : run.status, run.need)" wordless />
                    <b class="run-task">{{ run.task }}</b>
                    <span class="c3">{{ old(run) }}</span>
                    <span class="strip" role="img" :aria-label="strip(run)">
                        <i v-for="(state, i) in run.strip" :key="i" :class="state" />
                    </span>
                    <Status v-if="mark(run.script)" class="run-script" :said="mark(run.script)!" />
                </Link>
            </li>
        </ul>
    </nav>
</template>
