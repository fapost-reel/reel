<script setup lang="ts">
import { computed } from 'vue'
import { useForge } from '../forge'
import { link } from '../knowledge'
import type { SentSet } from '../specs'
import Command from './Command.vue'

/** Where the last edit of a specification's text and roadmap got. */
const props = defineProps<{ set: SentSet }>()

const forge = useForge()
const said = computed(() => {
    const reason = props.set.reason
    switch (props.set.state) {
        case 'sending':
            return 'Reel is sending it, as far as the level of the project says.'
        case 'waiting':
            return `Reel waits for the checks of the ${forge.value.request}, then merges it.`
        case 'merged':
            return 'It is merged into the default branch.'
        case 'opened':
            return reason || `The ${forge.value.request} is left open: at this level you merge it yourself.`
        case 'pushed':
            return reason || `The branch is pushed and no ${forge.value.request} was opened.`
        case 'kept':
            return reason || 'The branch stayed in your repository. Merge it with:'
        default:
            return reason || 'It was not sent through.'
    }
})
</script>

<!-- The reason may hold the forge's words: interpolated only, never markup. -->
<template>
    <div class="set-change" :class="{ fails: set.state === 'failed' }" role="status">
        <p><b>The last edit sent of this specification.</b> {{ said }}
            <a v-if="link(set.url)" :href="link(set.url)" target="_blank" rel="noreferrer">{{ forge.Request }} {{ forge.sigil }}{{ set.number }}</a>
            <template v-else-if="set.number">{{ forge.Request }} {{ forge.sigil }}{{ set.number }}</template>
        </p>
        <Command v-if="set.command" :text="set.command" />
    </div>
</template>
