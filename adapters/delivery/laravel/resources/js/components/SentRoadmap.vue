<script setup lang="ts">
import { computed } from 'vue'
import { useClock } from '../clock'
import { useForge } from '../forge'
import { link } from '../knowledge'
import { changes, type SentSet } from '../specs'
import Command from './Command.vue'

/** Where the last set of roadmap edits got. now is the server's time. */
const props = defineProps<{ set: SentSet; now: string }>()

const forge = useForge()
const filed = computed(() => props.set.edits.some((e) => e.action === 'file'))
const titles = computed(() => {
    const n = props.set.edits.length
    const many = changes(n)
    return {
        sending: 'Sending ' + many,
        waiting: many + (n === 1 ? ' is' : ' are') + ' waiting to be merged',
        merged: many + (n === 1 ? ' is' : ' are') + ' merged',
        opened: `The ${forge.value.request} is left open`,
        pushed: 'The branch is pushed',
        kept: 'The branch stayed in your repository',
        failed: 'The changes were not sent through',
    }
})

const said = computed(() => {
    const queued = filed.value ? 'The tasks are in the queue already. ' : ''
    const reason = props.set.reason
    switch (props.set.state) {
        case 'sending':
            return queued + 'Reel is taking the roadmap out of this Mac, as far as the level of the project says.'
        case 'waiting':
            return queued + `Reel waits for the checks of the ${forge.value.request}, then merges it.`
        case 'merged':
            return 'The roadmap on the default branch says so now.'
        case 'opened':
            return reason || 'At this level you merge it yourself.'
        case 'pushed':
            return reason || `No ${forge.value.request} was opened: at this level you open it yourself.`
        case 'kept':
            return reason || 'Nothing was sent. Merge it with:'
        default:
            return (reason || 'No reason was given.') + (filed.value ? ' The tasks are filed: link each to its item to send it again.' : '')
    }
})

const clock = useClock(() => props.now, () => true)
const ago = computed(() => {
    const minutes = Math.floor((clock.value - Date.parse(props.set.at)) / 60_000)
    const [n, unit] = minutes < 60 ? [minutes, 'minute'] : minutes < 1440 ? [Math.floor(minutes / 60), 'hour'] : [Math.floor(minutes / 1440), 'day']
    return n < 1 ? 'just now' : n + ' ' + unit + (n === 1 ? '' : 's') + ' ago'
})
</script>

<!-- The reason may hold the forge's words: interpolated only, never markup. -->
<template>
    <div class="set-change" :class="{ fails: set.state === 'failed' }" role="status">
        <p><b>{{ titles[set.state] }}</b> <span class="c3"> · {{ ago }}</span></p>
        <p>
            {{ said }}
            <a v-if="link(set.url)" :href="link(set.url)" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ set.number }}</a>
            <template v-else-if="set.number">{{ forge.Request }} {{ forge.sigil }}{{ set.number }}</template>
        </p>
        <p v-if="set.state === 'kept' || set.state === 'pushed'" class="c3"><code>{{ set.branch }}</code></p>
        <Command v-if="set.command" :text="set.command" />
    </div>
</template>
