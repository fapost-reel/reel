<script setup lang="ts">
import { router, usePage } from '@inertiajs/vue3'
import { computed, ref, shallowRef, watch } from 'vue'
import AppLayout from '../components/AppLayout.vue'
import Dock from '../components/Dock.vue'
import Journal from '../components/Journal.vue'
import NodePanel from '../components/NodePanel.vue'
import RouteTable from '../components/RouteTable.vue'
import RunStatus from '../components/RunStatus.vue'
import { useClock } from '../clock'
import { merge } from '../live'
import { choose, frameProps, useLive } from '../socket'
import type { Frame, JournalPart, Node, Run, Waiting } from '../types'

const props = defineProps<Frame & { run: Run | null; node: Node | null; journal: JournalPart; waiting: Waiting | null }>()

const held = shallowRef(merge(null, props.journal))
watch(
    () => props.journal,
    (part) => (held.value = merge(held.value, part)),
)

/** A stage not started that the person looks at instead of a node. */
const chosen = ref<string>()
watch(
    () => props.run?.id,
    () => (chosen.value = undefined),
)
// A stage that has started since shows its node.
const stage = computed(() => props.run?.stages.find((s) => s.name === chosen.value && s.nodes.length === 0))

const connection = useLive({
    project: props.project.id,
    run: () => props.run?.id ?? '',
    request: (part) =>
        part === 'run'
            ? { only: [...frameProps, 'run', 'node', 'journal', 'waiting'], headers: { 'X-Reel-After': String(held.value.cursor) } }
            : { only: frameProps },
})

// Bars grow only while the page hears from Reel.
const clock = useClock(
    () => props.now,
    () => connection.value === 'live' || connection.value === 'connecting',
)

function showNode(id: string) {
    chosen.value = undefined
    choose((done) =>
        router.get(
            '/projects/' + props.project.id + '/runs/' + props.run!.id,
            { node: id },
            { only: ['node'], preserveState: true, preserveScroll: true, onFinish: done },
        ),
    )
}

const page = usePage()

function loadOlder() {
    router.get(
        page.url,
        { before: held.value.events[0].seq },
        { only: ['journal'], preserveState: true, preserveScroll: true, preserveUrl: true, async: true },
    )
}
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" :run="run?.id">
        <template #title>
            <template v-if="run">
                <h1>{{ run.task }}</h1>
                <span class="tag">{{ run.class }}</span>
                <span class="tag">{{ run.mode }}</span>
            </template>
            <h1 v-else>{{ project.name }}</h1>
        </template>

        <div v-if="!run" class="empty">
            <h2>No runs yet</h2>
        </div>
        <template v-else>
            <RunStatus :run="run" :clock="clock" />
            <RouteTable :stages="run.stages" :clock="clock" :node="node?.id" :stage="stage?.name" @node="showNode" @stage="chosen = $event" />
            <div class="detail">
                <NodePanel :node="node" :stage="stage" :base-commit="run.baseCommit" />
                <Journal :events="held.events" :stages="run.stages" :older="held.older" :live="connection === 'live'" @older="loadOlder" />
            </div>
        </template>

        <template #dock>
            <Dock v-if="run && waiting" :waiting="waiting" />
        </template>
    </AppLayout>
</template>
