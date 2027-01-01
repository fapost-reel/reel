<script setup lang="ts">
import { trustBar, useUntrusted } from '../trust'
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useForge } from '../forge'
import { how, name, pausable, resumable, runnable, runOf, target, unmet, words } from '../queue'
import type { Held } from '../starts'
import type { Autopilot, Queue, QueueItem } from '../types'
import Command from './Command.vue'
import CopyId from './CopyId.vue'
import HeldLine from './HeldLine.vue'
import Icon from './Icon.vue'
import PullLink from './PullLink.vue'

/** A task on the board. One that has started keeps its place, and can be paused. */
const props = defineProps<{
    item: QueueItem
    queue: Queue
    autopilot: Autopilot
    /** The project's address. */
    at: string
    /** There is a card of its column to pass. */
    up?: boolean
    down?: boolean
    dragged?: boolean
    mark?: string
    turn?: string
    /** What holds its start by hand, if Reel said. */
    held?: Held
}>()
const forge = useForge()
const emit = defineEmits<{ open: []; start: []; pause: []; move: [by: -1 | 1]; grab: []; release: []; over: [event: DragEvent]; drop: [] }>()

// A task without a heading has its id for a title, which the card says already.
const about = computed(() => (props.item.title !== props.item.id && props.item.title) || props.item.goal)
const next = computed(() => props.item.id === props.queue.next)
const said = computed(() => words(props.item, props.queue, props.autopilot))
const inJig = computed(() => props.item.hold === 'paused' && !resumable(props.item))

function grab(event: DragEvent) {
    // Firefox starts no drag without data.
    event.dataTransfer?.setData('text/plain', props.item.id)
    emit('grab')
}

const untrusted = useUntrusted()
</script>

<template>
    <li
        class="board-card" :data-task="item.id" :class="[mark, { next, dragged, fixed: !pausable(item) && item.started }]" :draggable="!item.started || pausable(item)"
        @dragstart="grab" @dragend="emit('release')" @dragover.stop="emit('over', $event)" @drop.stop.prevent="emit('drop')"
    >
        <div class="board-name">
            <Link v-if="runOf(item)" :href="at + '/runs/' + runOf(item)" draggable="false"><b>{{ item.id }}</b></Link>
            <button v-else-if="!item.started" type="button" class="queue-id" aria-haspopup="dialog" @click="emit('open')"><b>{{ item.id }}</b></button>
            <b v-else>{{ item.id }}</b>
            <CopyId :id="item.id" />
        </div>
        <p v-if="about" class="board-goal c2" :title="item.goal || undefined">{{ about }}</p>
        <div class="board-tags">
            <span class="tag">{{ item.outside ? 'Not in the queue' : name(item.priority) }}</span>
            <span v-if="item.class" class="tag">{{ item.class }}</span>
            <span v-if="item.level !== '-'" class="tag">{{ target(item.level) }}</span>
            <span v-if="next" class="board-next">Goes next</span>
        </div>
        <p v-if="said" class="board-why c2">{{ said }} <Command v-if="inJig" :text="'jig task resume ' + item.id" /></p>
        <p v-if="item.pullLeft" class="board-why">{{ forge.Request }} <PullLink :url="item.pullLeft.url" /></p>
        <template v-if="!item.started">
            <p v-for="w in unmet(item)" :key="w.ref + w.on" class="board-why c2" :title="w.reason"><Icon name="link" />After <b>{{ target(w.on) }}</b>, which {{ how(w) }}</p>
        </template>
        <HeldLine v-if="held" :held="held" :at="at" />
        <div v-if="pausable(item) || up || down" class="board-moves" role="group" :aria-label="'Move ' + item.id">
            <button v-if="runnable(item)" type="button" class="btn small" :aria-label="'Run ' + item.id" :title="untrusted || 'Run'" :disabled="!!untrusted" :aria-describedby="untrusted ? trustBar : undefined" @click="emit('start')"><Icon name="runs" /></button>
            <button v-if="pausable(item)" type="button" class="btn small" :aria-label="(resumable(item) ? 'Resume ' : 'Pause ') + item.id" :title="resumable(item) ? 'Resume' : 'Pause'" @click="emit('pause')"><Icon :name="resumable(item) ? 'runs' : 'pause'" /></button>
            <button v-if="up" type="button" class="btn small" :aria-label="'Move ' + item.id + ' up'" title="Move up" @click="emit('move', -1)"><Icon name="up" /></button>
            <button v-if="down" type="button" class="btn small" :aria-label="'Move ' + item.id + ' down'" title="Move down" @click="emit('move', 1)"><Icon name="down" /></button>
        </div>
        <span v-if="turn" class="queue-turn">{{ turn }}</span>
    </li>
</template>
