<script setup lang="ts">
import { how, ofEpic, target } from '../queue'
import type { QueueItem, QueueWait } from '../types'
import NoData from './NoData.vue'

/** What a task is for and what it waits for, open under its row. The page keeps what was typed. */
defineProps<{ item: QueueItem; choices: QueueItem[]; lacks: string }>()
const on = defineModel<string>('on', { required: true })
const reason = defineModel<string>('reason', { required: true })
const emit = defineEmits<{ add: []; remove: [wait: QueueWait] }>()
</script>

<template>
    <div class="queue-links">
        <p class="queue-goal">
            <template v-if="item.goal">{{ item.goal }}</template>
            <template v-else-if="item.hold === 'stub'">It has no goal yet.</template>
            <NoData v-else why='Its task.md has no goal under "## Goal", or cannot be read' />
        </p>
        <h3>Waits for</h3>
        <ul v-if="item.waits.length">
            <li v-for="w in item.waits" :key="w.ref + w.on">
                <span>
                    <b>{{ target(w.on) }}</b> <span class="c3">{{ w.reason }}</span>
                    <span v-if="w.state === 'finished'" class="c3">, which {{ how(w) }}</span>
                </span>
                <span v-if="ofEpic(w)" class="c3">It comes with its epic.</span>
                <button v-else type="button" class="btn small" :aria-label="item.id + ' no longer waits for ' + target(w.on)" @click="emit('remove', w)">Remove</button>
            </li>
        </ul>
        <p v-else class="c3">Nothing.{{ item.hold === '' ? ' It can start as soon as its turn comes.' : '' }}</p>
        <form class="queue-add" @submit.prevent="emit('add')">
            <select v-model="on" class="field" aria-label="Task to wait for">
                <option value="" disabled>Choose a task</option>
                <option v-for="o in choices" :key="o.id" :value="o.id">{{ o.id }}{{ o.title ? ': ' + o.title : '' }}</option>
            </select>
            <input v-model="reason" type="text" class="field" aria-label="Why it waits" placeholder="Why it waits" />
            <button type="submit" class="btn" :aria-label="'Add what ' + item.id + ' waits for'">Add</button>
        </form>
        <p v-if="lacks" class="field-error" role="alert">{{ lacks }}</p>
    </div>
</template>
