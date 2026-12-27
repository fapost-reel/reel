<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useForge } from '../forge'
import { rows, rowsOutside, type Row, type Step } from '../route'
import { tickLabels } from '../timeline'
import type { Outside, Stage } from '../types'
import Icon from './Icon.vue'
import RouteFlow from './RouteFlow.vue'
import RouteRow from './RouteRow.vue'

/** What the browser remembers of the route, for every run. One that keeps nothing starts anew each time. */
function kept(key: string) {
    const name = 'reel.route.' + key
    const on = ref(false)
    try {
        on.value = localStorage.getItem(name) === 'yes'
    } catch { /* Nothing is kept. */ }
    watch(on, (now) => {
        try {
            localStorage.setItem(name, now ? 'yes' : 'no')
        } catch { /* Nothing is kept. */ }
    })
    return on
}
const folded = kept('folded')
/** Bars on a scale of time, rather than blocks with arrows. */
const timed = kept('timed')

const props = defineProps<{ stages: Stage[]; outside?: Outside[]; completed?: boolean; clock: number; node?: string; stage?: string; step?: Step | null }>()
const emit = defineEmits<{ node: [id: string]; stage: [name: string] }>()

/** The stage the person looks at: the one not started, or that of the node shown. */
const chosen = computed(() => props.stage ?? props.stages.find((s) => s.nodes.some((n) => n.id === props.node))?.name ?? '')
const table = computed(() => rows(props.stages, props.clock, chosen.value))
/** Where the run is now: said here too, for the rows may be folded. */
const place = computed(() => (props.step ? `${props.step.stage}, ${props.step.at} of ${props.stages.length}` : props.stages.length + ' stages'))
const forge = useForge()
const outside = computed(() => rowsOutside(props.outside ?? [], props.completed, props.clock, forge.value.request))
// The ticks start at the left edge, so the second one is the distance between the gridlines.
const grid = computed(() => (table.value.scale?.ticks[1]?.left ?? 100) + '%')
// How wide the bars' column is decides which words have room in it.
const axis = ref<HTMLElement>()
const width = ref(600)
let watcher: ResizeObserver | undefined
onMounted(() => {
    if (typeof ResizeObserver === 'undefined') return
    watcher = new ResizeObserver(([entry]) => (width.value = entry.contentRect.width || width.value))
    // The axis comes and goes with the timeline.
    watch(axis, (now, before) => {
        if (before) watcher!.unobserve(before)
        if (now) watcher!.observe(now)
    }, { immediate: true, flush: 'post' })
})
onBeforeUnmount(() => watcher?.disconnect())
const ticks = computed(() => (table.value.scale ? tickLabels(table.value.scale, width.value) : []))
const choose = (row: Row) => (row.node ? emit('node', row.node) : emit('stage', row.stage))
const selected = (node: string, stage: string) => (node ? !props.stage && node === props.node : stage === props.stage)
</script>

<template>
    <section class="route" :style="{ '--step': grid }" aria-label="Route">
        <div class="route-bar">
            <button type="button" class="route-fold" :aria-expanded="!folded" @click="folded = !folded"><Icon name="chevron" /><b>Stages</b><span class="c2">{{ place }}</span></button>
            <span v-if="!folded" class="seg" role="group" aria-label="Show the stages as">
                <button type="button" :aria-pressed="!timed" @click="timed = false">Flow</button>
                <button type="button" :aria-pressed="timed" @click="timed = true">Timeline</button>
            </span>
        </div>
        <RouteFlow v-if="!folded && !timed" :step="step" :stages="stages" :rows="[...table.rows, ...outside]" :selected="selected" @choose="choose" />
        <div v-else-if="!folded" role="table" aria-label="Timeline">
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
                @choose="choose(row)"
            />
        </div>
    </section>
</template>
