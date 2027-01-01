<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { columnOf, columns, dropOn, name, onBoard, startsRun, stepIn, turnsPause, type Column, type ColumnKey, type Move } from '../queue'
import { remember } from '../remember'
import type { Held } from '../starts'
import type { Autopilot, Queue, QueueItem } from '../types'
import Icon from './Icon.vue'
import QueueCard from './QueueCard.vue'

/** The queue as a board. A card's column is told by its state, so a drop on another one is a request: a run on In progress, a pause on Paused, its end out of it. */
const props = defineProps<{ queue: Queue; autopilot: Autopilot; at: string; starting?: string; holds?: Record<string, Held> }>()
const emit = defineEmits<{ open: [id: string]; start: [item: QueueItem]; pause: [item: QueueItem]; place: [item: QueueItem, move: Move, button: string] }>()

const all = computed(() => columns(props.queue))
const icons = { needs: 'waiting', progress: 'running', review: 'talk', staging: 'release', backlog: 'pending', paused: 'pause' } as const
/** The columns folded into a strip, which the browser remembers. A strip takes a drop as an open one does. */
const fold = (key: ColumnKey) => remember('reel.queue.folded.' + key)
const folded = reactive({ needs: fold('needs'), progress: fold('progress'), review: fold('review'), staging: fold('staging'), backlog: fold('backlog'), paused: fold('paused') })

// Held by its id, as in the list: a reload draws the cards anew.
const dragged = ref('')
const held = computed(() => onBoard(props.queue).find((i) => i.id === dragged.value))
const over = ref({ id: '', below: false })
const into = ref('')
function release() {
    dragged.value = into.value = ''
    over.value = { id: '', below: false }
}

const takes = (to: Column) => !!held.value && (startsRun(held.value, to.key) || turnsPause(held.value, to.key))
/** Where the held task lands on this card: only among its own column, since a place gives it no other. */
const lands = (item: QueueItem, below: boolean) =>
    held.value && !held.value.started && !item.started && columnOf(held.value) === columnOf(item) ? dropOn(held.value, item, below) : undefined

function hover(column: Column, event: DragEvent) {
    over.value = { id: '', below: false }
    into.value = takes(column) ? column.key : ''
    if (into.value) event.preventDefault()
}
function hoverCard(column: Column, item: QueueItem, event: DragEvent) {
    const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
    const below = event.clientY > box.top + box.height / 2
    if (!lands(item, below)) return hover(column, event)
    into.value = ''
    over.value = { id: item.id, below }
    event.preventDefault()
}
function drop(column: Column) {
    const item = held.value
    if (item && startsRun(item, column.key)) emit('start', item)
    else if (item && takes(column)) emit('pause', item)
    release()
}
function dropCard(column: Column, on: QueueItem) {
    const item = held.value
    const move = lands(on, over.value.below)
    if (!item || !move) return drop(column)
    release()
    emit('place', item, move, '')
}

const mark = (id: string) => (over.value.id !== id ? '' : over.value.below ? 'below' : 'above')
/** The priority the held task would get here, when it is another. */
function turn(item: QueueItem) {
    const to = over.value.id === item.id ? lands(item, over.value.below)?.priority : undefined
    return to === undefined || !held.value ? '' : name(held.value.priority) + ' → ' + name(to < 0 ? '-' : String(to))
}
</script>

<template>
    <div class="board">
        <section
            v-for="c in all" :key="c.key" class="board-column" :class="['on-' + c.key, { target: into === c.key, folded: folded[c.key] }]" :aria-labelledby="'b-' + c.key"
            @dragover="hover(c, $event)" @drop.prevent="drop(c)"
        >
            <h2 :id="'b-' + c.key" class="board-head">
                <button type="button" :aria-expanded="!folded[c.key]" :title="folded[c.key] ? 'Unfold' : 'Fold'" @click="folded[c.key] = !folded[c.key]">
                    <Icon :name="icons[c.key]" /><span>{{ c.title }}</span> <span class="c3">{{ c.items.length }}</span><Icon name="chevron" />
                </button>
            </h2>
            <TransitionGroup v-if="!folded[c.key]" tag="ul" name="board" class="board-cards">
                <QueueCard
                    v-for="i in c.items" :key="i.id" :item="i" :queue="queue" :autopilot="autopilot" :at="at"
                    :up="!!stepIn(c, i, -1)" :down="!!stepIn(c, i, 1)" :dragged="dragged === i.id || starting === i.id" :mark="mark(i.id)" :turn="turn(i)" :held="holds?.[i.id]"
                    @open="emit('open', i.id)" @start="emit('start', i)" @pause="emit('pause', i)" @grab="dragged = i.id" @release="release"
                    @move="emit('place', i, stepIn(c, i, $event)!, `Move ${i.id} ${$event < 0 ? 'up' : 'down'}`)"
                    @over="hoverCard(c, i, $event)" @drop="dropCard(c, i)"
                />
            </TransitionGroup>
            <p v-if="!c.items.length && !folded[c.key]" class="board-none c3">{{ c.none }}</p>
        </section>
    </div>
</template>
