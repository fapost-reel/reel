<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useForge } from '../forge'
import { rows, rowsOutside } from '../route'
import { tickLabels } from '../timeline'
import type { Outside, Stage } from '../types'
import RouteRow from './RouteRow.vue'

const props = defineProps<{ stages: Stage[]; outside?: Outside[]; completed?: boolean; clock: number; node?: string; stage?: string }>()
defineEmits<{ node: [id: string]; stage: [name: string] }>()

/** The stage the person looks at: the one not started, or that of the node shown. */
const chosen = computed(() => props.stage ?? props.stages.find((s) => s.nodes.some((n) => n.id === props.node))?.name ?? '')
const table = computed(() => rows(props.stages, props.clock, chosen.value))
const forge = useForge()
const outside = computed(() => rowsOutside(props.outside ?? [], props.completed, props.clock, forge.value.request))
// The ticks start at the left edge, so the second one is the distance between the gridlines.
const step = computed(() => (table.value.scale?.ticks[1]?.left ?? 100) + '%')
// How wide the bars' column is decides which words have room in it.
const axis = ref<HTMLElement>()
const width = ref(600)
let watcher: ResizeObserver | undefined
onMounted(() => {
    if (typeof ResizeObserver === 'undefined') return
    watcher = new ResizeObserver(([entry]) => (width.value = entry.contentRect.width || width.value))
    watcher.observe(axis.value!)
})
onBeforeUnmount(() => watcher?.disconnect())
const ticks = computed(() => (table.value.scale ? tickLabels(table.value.scale, width.value) : []))
const selected = (node: string, stage: string) => (node ? !props.stage && node === props.node : stage === props.stage)
</script>

<template>
    <div class="route" role="table" aria-label="Route" :style="{ '--step': step }">
        <div class="row head" role="row">
            <span role="columnheader">Stage</span>
            <span role="columnheader">Tokens</span>
            <span role="columnheader">Time</span>
            <span ref="axis" class="track" role="columnheader">
                <span class="sr">What happened</span>
                <span v-for="tick in ticks" :key="tick.at" class="tick" :style="{ left: tick.left + '%' }" aria-hidden="true">
                    {{ tick.text }}
                </span>
            </span>
        </div>
        <RouteRow
            v-for="row in [...table.rows, ...outside]"
            :key="row.key"
            :row="row"
            :track="width"
            :selected="!row.attempt && selected(row.node, row.stage)"
            @choose="row.node ? $emit('node', row.node) : $emit('stage', row.stage)"
        />
    </div>
</template>
