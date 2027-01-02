<script setup lang="ts">
import { computed } from 'vue'
import { useClock } from '../clock'
import { useForge } from '../forge'
import { called, decisions, link, type SentSet } from '../knowledge'
import Command from './Command.vue'

/** Where the last set of decisions got. now is the server's time. */
const props = defineProps<{ set: SentSet; now: string }>()

const forge = useForge()
/** An edit goes alone, so its set is named by the one document. */
const edit = computed(() => props.set.decisions.find((d) => d.verdict === 'edit'))
const titles = computed(() => {
    if (edit.value) {
        const mine = 'our edit of ' + called(edit.value)
        return {
            sending: 'Sending y' + mine,
            waiting: 'Y' + mine + ' is waiting to be merged',
            merged: 'Y' + mine + ' is merged',
            opened: 'Y' + mine + ' is waiting to be merged',
            pushed: 'Y' + mine + ' is on a branch of its own',
            kept: 'Y' + mine + ' stayed in your repository',
            failed: 'Y' + mine + ' was not sent through',
        }
    }
    const n = props.set.decisions.length
    const many = decisions(n)
    return {
        sending: 'Sending ' + many,
        waiting: many + (n === 1 ? ' is' : ' are') + ' waiting to be merged',
        merged: many + (n === 1 ? ' is' : ' are') + ' merged',
        opened: `The ${forge.value.request} is left open`,
        pushed: 'The branch is pushed',
        kept: 'The branch stayed in your repository',
        failed: 'The decisions were not sent through',
    }
})

const said = computed(() => {
    switch (props.set.state) {
        case 'sending':
            return `Reel is taking ${edit.value ? 'it' : 'the decisions'} out of this Mac, as far as the level of the project says.`
        case 'waiting':
            return `Reel waits for the checks of the ${forge.value.request}, then merges it.`
        case 'merged':
            return (edit.value ? 'It is' : 'They are') + ' in force for every run that starts from now.'
        case 'opened':
            return props.set.reason || 'At this level you merge it yourself.'
        case 'pushed':
            return props.set.reason || `No ${forge.value.request} was opened: at this level you open it yourself.`
        case 'kept':
            return props.set.reason || 'Nothing was sent. Merge it with:'
        default:
            return props.set.reason || 'No reason was given.'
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
