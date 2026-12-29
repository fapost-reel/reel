<script setup lang="ts">
import { computed } from 'vue'
import { duration, named } from '../format'
import type { Row, Step } from '../route'
import { execution, type Said } from '../status'
import type { Stage } from '../types'
import Icon from './Icon.vue'
import Status from './Status.vue'

/** The route as blocks with arrows: a block for each stage, with the number of its round once it was gone through again. */
const props = defineProps<{ stages: Stage[]; rows: Row[]; step?: Step | null; selected: (node: string, stage: string) => boolean }>()
defineEmits<{ choose: [row: Row] }>()

interface Block { key: string; name: string; executor: string; who: string; said: Said; told: string; kind: string; passes: Row[]; last: Row; outside: boolean }

const blocks = computed<Block[]>(() => {
    const out: Block[] = []
    for (const row of props.rows) {
        if (row.attempt) continue
        const block = out.at(-1)
        if (block && block.name === row.stage && row.node) {
            block.passes.push(row)
            block.last = row
            continue
        }
        const stage = props.stages.find((s) => s.name === row.stage)
        out.push({ key: row.key, name: row.stage, executor: stage ? named(stage.executor) : 'outside Reel', who: stage ? [stage.executor.runtime, stage.executor.model].filter(Boolean).join(' · ') : 'outside Reel', said: row.said, told: '', kind: '', passes: [row], last: row, outside: !stage })
    }
    for (const b of out) {
        const { last } = b
        const ms = b.passes.reduce((sum, r) => sum + (r.ms ?? 0), 0)
        // What goes on now, or else how long all its rounds took.
        b.said = last.said
        b.kind = last.bars.at(-1)?.kind ?? ''
        b.told = last.label.replace(' outside for', '') || (!b.outside && last.said.icon === 'pending' && last.said.label) || (b.passes.some((r) => r.ms !== null) ? duration(ms) : last.note || last.said.label)
        if (b.kind === 'waiting' && !last.label.startsWith('waiting')) b.kind = ''
    }
    // The wait is written at the node before it. The block that waits is the one the run is at.
    const from = out.find((b) => b.kind === 'waiting')
    const to = props.step?.kind === 'waiting' ? out.find((b) => b.name === props.step!.stage) : undefined
    if (to) to.said = execution('waiting')
    if (from && to && from !== to) {
        Object.assign(to, { kind: 'waiting', told: from.told })
        const ms = from.passes.reduce((sum, r) => sum + (r.ms ?? 0), 0)
        Object.assign(from, { kind: '', told: from.passes.some((r) => r.ms !== null) ? duration(ms) : from.said.label })
    }
    return out
})
/** Behind the run, at work or waiting now, or still to come. */
const state = (b: Block) => (['running', 'waiting', 'failed', 'unknown'].includes(b.kind) ? b.kind : b.said.icon === 'completed' ? 'done' : 'coming')
const now = (b?: Block) => !!b && ['running', 'waiting'].includes(state(b))
const on = (b: Block) => b.passes.some((r) => props.selected(r.node, r.stage))
</script>

<template>
    <ol class="flow">
        <li v-for="(b, at) in blocks" :key="b.key" :class="{ passed: state(b) === 'done', leads: now(blocks[at + 1]) }">
            <div class="flow-block" :class="[state(b), { on: on(b), outside: b.outside }]">
                <span class="flow-name">
                    <Status :said="b.said" wordless />
                    <button type="button" class="row-button" :aria-current="on(b) ? 'true' : undefined" @click="$emit('choose', b.last)">{{ b.name }}</button>
                </span>
                <span class="flow-who c3" :title="b.executor">{{ b.who }}</span>
                <span v-for="line in b.last.more" :key="line" class="flow-more">{{ line }}</span>
                <span class="flow-foot">
                    <span class="flow-said">{{ b.told }}</span>
                    <!-- The number alone, so that a block keeps its size however often it is gone through. -->
                    <span v-if="b.passes.length > 1" :key="b.passes.length" class="flow-pass" :title="'Round ' + b.passes.length"><span class="sr">round </span>{{ b.passes.length }}</span>
                </span>
            </div>
            <Icon name="chevron" class="flow-arrow" />
        </li>
    </ol>
</template>
