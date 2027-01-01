<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useForge } from '../forge'
import { how, name, neededBy, runOf, standing, target, unmet, words } from '../queue'
import type { Held } from '../starts'
import type { Autopilot, Queue, QueueItem } from '../types'
import Command from './Command.vue'
import CopyId from './CopyId.vue'
import HeldLine from './HeldLine.vue'
import Icon from './Icon.vue'
import PullLink from './PullLink.vue'
import Status from './Status.vue'

/** A task of the queue. One under way has no handle and no buttons: it is past being arranged. */
const props = defineProps<{
    item: QueueItem
    queue: Queue
    autopilot: Autopilot
    /** The project's address. */
    at: string
    under?: boolean
    /** Under its epic the group says no priority, so the row does. */
    epic?: boolean
    /** Its waits are open under the row. */
    open?: boolean
    first?: boolean
    last?: boolean
    dragged?: boolean
    /** Where the dragged task would land: "above", "below" or "". */
    mark?: string
    /** The priority the dragged task would get here, "" for none. */
    turn?: string
    /** What holds its start by hand, if Reel said. */
    held?: Held
}>()
const forge = useForge()
const emit = defineEmits<{
    toggle: []
    pause: []
    move: [by: -1 | 1]
    grab: []
    release: []
    over: [event: DragEvent]
    drop: []
}>()

const waiters = computed(() => neededBy(props.queue.items, props.item.id))
const said = computed(() => words(props.item, props.queue, props.autopilot))
const paused = computed(() => !props.under && (props.item.hold === 'paused' || props.item.pauseAsked))
// A task paused in Jig is brought back there, and one already held by that gets no second pause.
const pausable = computed(() => props.item.pauseAsked || props.item.hold !== 'paused')
const tag = computed(() => (!props.item.run && !props.item.last ? 'Jig' : props.item.mode === 'manual' ? 'Manual' : 'Autopilot'))

function grab(event: DragEvent) {
    // Firefox starts no drag without data.
    event.dataTransfer?.setData('text/plain', props.item.id)
    emit('grab')
}
</script>

<template>
    <li
        class="queue-row" :data-task="item.id" :class="[mark, { under, paused, dragged }]"
        @dragover="emit('over', $event)" @drop.prevent="emit('drop')"
    >
        <span v-if="!under" class="grip" draggable="true" title="Drag to move" aria-hidden="true" @dragstart="grab" @dragend="emit('release')"><Icon name="grip" /></span>
        <div class="queue-task" :title="open ? undefined : item.goal || undefined">
            <template v-if="under">
                <Link v-if="runOf(item)" :href="at + '/runs/' + runOf(item)"><b>{{ item.id }}</b></Link>
                <b v-else>{{ item.id }}</b>
            </template>
            <button v-else type="button" class="queue-id" :aria-expanded="open" @click="emit('toggle')"><b>{{ item.id }}</b></button>
            <CopyId :id="item.id" />
            <span v-if="item.class" class="tag">{{ item.class }}</span>
            <span v-if="under" class="tag">{{ tag }}</span>
            <span v-else-if="epic" class="tag">{{ name(item.priority) }}</span>
            <p v-if="item.title" class="queue-title c2">{{ item.title }}</p>
        </div>
        <Status :said="standing(item, queue)" />
        <div class="queue-why c2">
            <p v-if="said">{{ said }} <Command v-if="!under && item.hold === 'paused' && !item.pauseAsked" :text="'jig task resume ' + item.id" /></p>
            <p v-if="item.pullLeft">{{ forge.Request }} <PullLink :url="item.pullLeft.url" /></p>
            <ul v-if="!under && unmet(item).length">
                <li v-for="w in unmet(item)" :key="w.ref + w.on">
                    Waits for <b>{{ target(w.on) }}</b>, which {{ how(w) }}. <span class="c3">Why: {{ w.reason.replace(/\.$/, '') }}.</span>
                </li>
            </ul>
            <HeldLine v-if="held" :held="held" :at="at" />
            <p v-if="waiters.length" class="c3">Needed by {{ waiters.join(', ') }}.</p>
        </div>
        <span v-if="under" class="c3 queue-was">{{ item.outside ? 'Not in the queue' : name(item.priority) }}</span>
        <template v-else>
            <span v-if="turn" class="queue-turn">{{ turn }}</span>
            <div class="queue-moves" role="group" :aria-label="'Move ' + item.id">
                <button type="button" class="btn small" :aria-expanded="open" :aria-label="'What ' + item.id + ' waits for'" title="What it waits for" @click="emit('toggle')"><Icon name="link" /></button>
                <button v-if="pausable" type="button" class="btn small" :aria-label="(item.pauseAsked ? 'Resume ' : 'Pause ') + item.id" :title="item.pauseAsked ? 'Resume' : 'Pause'" @click="emit('pause')"><Icon :name="item.pauseAsked ? 'runs' : 'pause'" /></button>
                <span v-else class="queue-gap"></span>
                <button type="button" class="btn small" :aria-disabled="first" :aria-label="'Move ' + item.id + ' up'" title="Move up" @click="emit('move', -1)"><Icon name="up" /></button>
                <button type="button" class="btn small" :aria-disabled="last" :aria-label="'Move ' + item.id + ' down'" title="Move down" @click="emit('move', 1)"><Icon name="down" /></button>
            </div>
            <slot />
        </template>
    </li>
</template>
