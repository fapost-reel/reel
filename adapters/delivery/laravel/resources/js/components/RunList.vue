<script lang="ts">
import { reactive } from 'vue'

// The projects whose finished runs a person unfolded. It lives with the window, as each visit
// makes the list anew.
const unfolded = reactive(new Set<string>())
</script>

<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onMounted, ref } from 'vue'
import type { Project, RunEntry } from '../types'
import Icon from './Icon.vue'
import RunRow from './RunRow.vue'

/** The runs of a project: what goes on or waits on top, the finished folded under their count. */
// current is the run that is open, task its task.
const props = defineProps<{ project: Project; runs: RunEntry[]; current?: string; task?: string; now: string }>()

const open = computed(() => unfolded.has(props.project.id))
function toggle() {
    if (!unfolded.delete(props.project.id)) unfolded.add(props.project.id)
}

// An earlier run may have no row: then the row of its task, the first, which is the last run's,
// stands for it.
const marked = computed(() => props.runs.find((r) => r.id === props.current) ?? props.runs.find((r) => r.task === props.task))
const markOf = (run: RunEntry) => (run.id !== marked.value?.id ? undefined : run.id === props.current ? 'page' : 'true')

const going = computed(() => props.runs.filter((r) => !r.finished))
const finished = computed(() => props.runs.filter((r) => r.finished))
// Folded, the open run is still seen.
const seen = computed(() => (open.value ? finished.value : finished.value.filter((r) => r.id === marked.value?.id)))

const list = ref<HTMLElement>()
onMounted(() => list.value?.querySelector('[aria-current]')?.scrollIntoView?.({ block: 'nearest' }))
</script>

<template>
    <nav ref="list" class="runs" aria-label="Runs">
        <p v-if="runs.length === 0" class="c3 runs-none">No runs yet. <Link class="nowrap" :href="'/projects/' + project.id + '/queue'">Open the queue</Link></p>
        <template v-else>
            <ul v-if="going.length">
                <RunRow v-for="run in going" :key="run.id" :project="project.id" :run="run" :current="markOf(run)" :now="now" />
            </ul>
            <template v-if="finished.length">
                <button type="button" class="runs-fold" :class="{ shut: !open }" :aria-expanded="open" @click="toggle">
                    <Icon name="chevron" />Finished <span class="c3">{{ finished.length }}</span>
                </button>
                <ul v-if="seen.length">
                    <RunRow v-for="run in seen" :key="run.id" :project="project.id" :run="run" :current="markOf(run)" :now="now" />
                </ul>
            </template>
        </template>
    </nav>
</template>
