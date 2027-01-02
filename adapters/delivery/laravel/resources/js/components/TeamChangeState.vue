<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { moment } from '../format'
import type { TeamChange } from '../settings'
import Command from './Command.vue'

/** Where the last change of the team's file got. */
const props = defineProps<{ change: TeamChange; retry: boolean; busy: boolean }>()
defineEmits<{ again: [] }>()

// An address that is no web address is shown as a number and not followed.
const link = computed(() => (props.change.url.startsWith('https://') ? props.change.url : ''))

const forge = useForge()
const titles = computed(() => ({
    sending: 'Sending the change',
    waiting: 'Waiting to be merged',
    merged: 'Merged',
    opened: `The ${forge.value.request} is left open`,
    pushed: 'The branch is pushed',
    kept: 'The branch stayed in your repository',
    failed: 'The change was not sent through',
}))

// What happens next, or what the level did where Reel gave no reason of its own.
const said = computed(() => {
    switch (props.change.state) {
        case 'sending':
            return 'Reel is taking the change out of this Mac, as far as the level of the project says.'
        case 'waiting':
            return `Reel waits for the checks of the ${forge.value.request}, then merges it.`
        case 'merged':
            return 'Pull main to use this in runs you start yourself.'
        case 'opened':
            return props.change.reason || 'At this level you merge it yourself.'
        case 'pushed':
            return props.change.reason || `No ${forge.value.request} was opened: at this level you open it yourself.`
        case 'kept':
            return props.change.reason || 'Nothing was sent. Merge it with:'
        default:
            return props.change.reason || 'No reason was given.'
    }
})
</script>

<!-- The reason may hold the forge's words: interpolated only, never markup. -->
<template>
    <div class="set-change" :class="{ fails: change.state === 'failed' }" role="status">
        <p>
            <b>{{ titles[change.state] }}</b>
            <span class="c3"> · {{ moment(change.at) }}</span>
        </p>
        <p>{{ said }}</p>
        <p v-if="change.number || link">
            <a v-if="link" :href="link" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ change.number }}</a>
            <template v-else>{{ forge.Request }} {{ forge.sigil }}{{ change.number }}</template>
        </p>
        <p class="c3">
            <code>{{ change.branch }}</code>
            <template v-if="change.keys?.length"> · {{ change.keys.join(', ') }}</template>
        </p>
        <Command v-if="change.command" :text="change.command" />
        <template v-if="change.state === 'failed'">
            <button v-if="retry" type="button" class="btn" :disabled="busy" @click="$emit('again')">Try again</button>
            <p v-else class="c2">To try again, set the values below and show the change.</p>
        </template>
    </div>
</template>
