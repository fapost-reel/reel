<script setup lang="ts">
import { trustBar, useUntrusted } from '../trust'
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useForge } from '../forge'
import { nothingNext, sections, underWay, words } from '../queue'
import { useStart } from '../start'
import type { Autopilot, FirstRun } from '../types'
import ChooseAccount from './ChooseAccount.vue'
import Icon from './Icon.vue'
import Window from './Window.vue'

/** What a project without runs says: where its tasks are, and which one to run. */
const props = defineProps<{ project: string; autopilot: Autopilot; first?: FirstRun }>()

const at = computed(() => '/projects/' + props.project)
const queue = computed(() => props.first?.queue)
const next = computed(() => queue.value?.items.find((i) => i.id === queue.value?.next))
const waits = computed(() => sections(queue.value?.items ?? []).reduce((sum, s) => sum + s.items.length, 0))
const under = computed(() => underWay(queue.value?.items ?? []).length)
const counted = computed(() => {
    const parts = []
    if (waits.value) parts.push(waits.value + (waits.value === 1 ? ' waits' : ' wait'))
    if (under.value) parts.push(under.value + (under.value === 1 ? ' is' : ' are') + ' under way in Jig')
    return parts.join(' and ')
})
/** A hotfix runs alone, though the queue still names a next task. */
const startable = computed(() => !props.first?.why && !queue.value?.alone.length)

const { busy, refusal, logins, starting, start, choose } = useStart((path) => at.value + path)
const forge = useForge()
function close() {
    logins.value = []
    refusal.value = ''
}

const untrusted = useUntrusted()
</script>

<template>
    <div class="first">
        <h2>No runs yet</h2>
        <p v-if="queue?.error" class="banner fails" role="alert">
            <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ queue.error }}</span>
        </p>
        <template v-else-if="queue">
            <p v-if="counted" class="first-said">
                The tasks of this project are in the queue: {{ counted }}.
                <Link class="nowrap" :href="at + '/queue'">Open the queue</Link>
            </p>
            <p v-else class="first-said">The queue is empty too. Describe the work and Reel makes a task of it.</p>
            <section v-if="next" class="first-next" aria-labelledby="first-next">
                <h2 id="first-next" class="queue-head">Next in the queue</h2>
                <div class="first-row">
                    <div class="queue-task">
                        <b>{{ next.id }}</b>
                        <span v-if="next.class" class="tag">{{ next.class }}</span>
                        <p class="queue-title c2">{{ next.title }}</p>
                    </div>
                    <button v-if="startable" type="button" class="btn primary" :disabled="busy || !!untrusted" :aria-describedby="untrusted ? trustBar : undefined" @click="start(next.id)">Run this task</button>
                    <p class="first-why c2">{{ first?.why ? 'It cannot be run now. ' + first.why : words(next, queue, autopilot) }}</p>
                </div>
            </section>
            <p v-else-if="counted" class="first-said"><b>Nothing can start now.</b> {{ nothingNext(queue) }}</p>
        </template>
        <!-- Outside the block: it stays when a refresh names another task, or none. -->
        <p v-if="busy && starting" class="first-said" role="status">Starting {{ starting }}. Reel asks git and {{ forge.service }} first, which takes a few seconds.</p>
        <p v-if="refusal && !logins.length" class="tone-fail" role="alert">{{ refusal }}</p>
        <Link class="btn" :class="{ primary: queue && !next }" :href="at + '/tasks/new'">New task</Link>
        <Window v-if="logins.length" title="Choose an account" @close="close">
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <ChooseAccount :logins="logins" :busy="busy" @choose="choose" />
        </Window>
    </div>
</template>
